package api

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/config"
	"github.com/itsneel/runloom/workflows/internal/filenode"
	"github.com/itsneel/runloom/workflows/internal/model"
)

type runFileStorage struct {
	repo  access.Repository
	vault *access.SecretVault
	root  string
}

type runArchive struct {
	zip         *zip.Writer
	count       int
	unavailable []string
}

// Stage one entry so a disappearing or oversize object cannot leave a partial file in the ZIP.
func (a *runArchive) add(name string, read func(io.Writer) error) error {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00:") {
		a.unavailable = append(a.unavailable, "File with an unsupported archive path")
		return nil
	}
	f, err := os.CreateTemp("", "runloom-entry-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := read(f); err != nil {
		a.unavailable = append(a.unavailable, name)
		return nil
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	entry, err := a.zip.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
	if err != nil {
		return err
	}
	if _, err = io.Copy(entry, f); err != nil {
		return err
	}
	a.count++
	return nil
}

func (a *runArchive) storageFiles(
	ctx context.Context,
	service *runFileStorage,
	team, run string,
	refs []filenode.Reference,
) error {
	if len(refs) == 0 {
		return nil
	}
	limit, err := filenode.DeploymentLimit(config.Value("RUNLOOM_FILE_MAX_SIZE_MB"))
	if err != nil {
		return err
	}
	state, _, err := service.repo.Module("secrets").ReadOwned(ctx)
	if err != nil {
		return err
	}
	secrets := map[string]string{}
	seen := map[string]bool{}
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return err
		}
		c, ok := state.ResolveStorage(team, ref.ConnectionID)
		scoped, err := c.Connection.ForRun(run)
		name := "storage/" + ref.ConnectionID + "/" + ref.Path
		if !ok || c.TeamID != team || err != nil || scoped.Location() != ref.Location {
			a.unavailable = append(a.unavailable, name)
			continue
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		err = a.add(name, func(dst io.Writer) error {
			var secret string
			if scoped.Secret != "" {
				var ok bool
				secret, ok = secrets[scoped.Secret]
				if !ok {
					if service.vault == nil {
						return errors.New("credentials unavailable")
					}
					var err error
					secret, err = service.vault.Resolve(ctx, team, scoped.Secret)
					if err != nil {
						return err
					}
					secrets[scoped.Secret] = secret
				}
			}
			op := filenode.Operation{
				Action:            "read",
				ConnectionID:      ref.ConnectionID,
				Path:              ref.Path,
				AllowedExtensions: []string{ref.Extension},
			}
			if ref.MaxBytes > 0 {
				op.MaxSizeBytes = &ref.MaxBytes
			}
			return filenode.Download(ctx, scoped, team, secret, service.root, op, limit, dst)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Each accepted upload publishes its bytes and receipt in one directory rename.
func (a *runArchive) reviewFiles(ctx context.Context, root, run string) error {
	dir, err := os.OpenRoot(path.Join(root, run))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	slots, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return err
	}
	for _, slot := range slots {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !slot.IsDir() || !strings.HasPrefix(slot.Name(), "review-") {
			continue
		}
		var receipt model.ReviewFile
		raw, err := dir.ReadFile(slot.Name() + "/receipt.json")
		if err != nil || json.Unmarshal(raw, &receipt) != nil ||
			path.Dir(receipt.Path) != run+"/"+slot.Name() {
			a.unavailable = append(a.unavailable, "review/"+slot.Name())
			continue
		}
		basename := path.Base(receipt.Path)
		name := "review/" + basename
		err = a.add(name, func(dst io.Writer) error {
			file, err := dir.Open(slot.Name() + "/" + basename)
			if err != nil {
				return err
			}
			defer file.Close()
			info, err := file.Stat()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || info.Size() != receipt.Size {
				return errors.New("upload changed")
			}
			_, err = io.CopyN(dst, file, receipt.Size)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) downloadRunFiles(w http.ResponseWriter, r *http.Request) {
	role, _ := r.Context().Value(teamRoleKey{}).(string)
	team := r.Header.Get("X-Runloom-Team")
	if role == "" || team == "" || s.fileStorage == nil {
		writeError(w, 403, errors.New("team access required"))
		return
	}
	record, err := s.modules.Runs.GetRun(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	run := record.TemporalRunID
	id, err := uuid.Parse(run)
	if err != nil || id.String() != run {
		writeError(w, 404, errors.New("no files available for this run"))
		return
	}
	f, err := os.CreateTemp("", "runloom-archive-*.zip")
	if err != nil {
		writeError(w, 503, err)
		return
	}
	handedOff := false
	defer func() {
		if !handedOff {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	archive := &runArchive{zip: zip.NewWriter(f)}
	if record.State != nil {
		err = archive.storageFiles(r.Context(), s.fileStorage, team, run, record.State.Files)
	}
	if err == nil {
		err = archive.reviewFiles(r.Context(), s.reviewMount(team), run)
	}
	if err != nil {
		writeError(w, 503, err)
		return
	}
	if archive.count == 0 {
		if len(archive.unavailable) > 0 {
			writeError(
				w,
				409,
				errors.New(
					"the files recorded for this run are no longer available at their "+
						"storage locations",
				),
			)
			return
		}
		writeError(w, 404, errors.New("no files available for this run"))
		return
	}
	if len(archive.unavailable) > 0 {
		slices.Sort(archive.unavailable)
		entry, e := archive.zip.Create("unavailable-files.json")
		if e == nil {
			e = json.NewEncoder(entry).Encode(archive.unavailable)
		}
		if e != nil {
			writeError(w, 503, e)
			return
		}
	}
	if err = archive.zip.Close(); err != nil {
		writeError(w, 503, err)
		return
	}
	size, err := f.Seek(0, io.SeekCurrent)
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		writeError(w, 503, err)
		return
	}
	response, ok := w.(*auditResponse)
	if !ok {
		writeError(w, 503, errors.New("audit unavailable"))
		return
	}
	response.file = f
	handedOff = true
	w.Header().Set("Content-Type", "application/zip")
	w.Header().
		Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"run-%s-files.zip\"", run))
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.WriteHeader(200)
}
