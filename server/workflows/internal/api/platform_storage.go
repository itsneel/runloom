package api

import (
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/filenode"
)

type storageListItem struct {
	filenode.Connection
	PlatformManaged bool `json:"platform_managed,omitempty"`
	ExistingFiles   bool `json:"existing_files,omitempty"`
}

type storageTeam struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Reject overlapping locations across teams. An assignment inside the target
// team's own folder of a global location does not broaden access.
func storageScopesOverlap(a, b access.StoredStorageConnection) bool {
	x, y := a.Connection, b.Connection
	if a.TeamID == b.TeamID || x.Provider != y.Provider || x.Container != y.Container ||
		x.Account != y.Account {
		return false
	}
	contains := func(root, child string) bool {
		return root == "" || root == child || strings.HasPrefix(child, root+"/")
	}
	if a.TeamID == "" && contains(path.Join(x.Prefix, b.TeamID), y.Prefix) {
		return false
	}
	if b.TeamID == "" && contains(path.Join(y.Prefix, a.TeamID), x.Prefix) {
		return false
	}
	return contains(x.Prefix, y.Prefix) || contains(y.Prefix, x.Prefix)
}

func (g *Gateway) platformStorage(w http.ResponseWriter, r *http.Request) {
	actor := principal(r).ID
	if r.Method == http.MethodGet {
		state, _, err := g.Directory.Repo.Read(r.Context())
		if err != nil {
			accessError(w, err)
			return
		}
		if state.PlatformRoles[actor] != "platform_admin" {
			accessError(w, access.ErrForbidden)
			return
		}
		teams := []storageTeam{}
		for _, o := range state.Orgs {
			for _, t := range o.Teams {
				teams = append(teams, storageTeam{t.ID, o.Name + " / " + t.Name})
			}
		}
		items := []access.StoredStorageConnection{}
		for _, c := range state.StorageConnections {
			if c.PlatformManaged {
				items = append(items, c)
			}
		}
		sort.Slice(teams, func(i, j int) bool { return teams[i].Label < teams[j].Label })
		sort.Slice(
			items,
			func(i, j int) bool { return items[i].Connection.ID < items[j].Connection.ID },
		)
		writeJSON(w, 200, map[string]any{"teams": teams, "items": items})
		return
	}
	var record access.StoredStorageConnection
	if err := decodeJSON(w, r, &record); err != nil {
		writeError(w, 400, fmt.Errorf("invalid storage location"))
		return
	}
	id := r.PathValue("connection")
	suffix, ok := strings.CutPrefix(id, access.PlatformStoragePrefix)
	uid, err := uuid.Parse(suffix)
	if !ok || err != nil || uid.String() != suffix {
		writeError(w, 400, fmt.Errorf("invalid platform connection ID"))
		return
	}
	c := &record.Connection
	c.ID = id
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || utf8.RuneCountInString(c.Name) > 120 || strings.Contains(c.Prefix, "//") {
		writeError(w, 400, fmt.Errorf("check the connection name and base path"))
		return
	}
	c.Prefix = strings.Trim(c.Prefix, "/")
	if c.Provider != "azure" && c.Account != "" || c.Provider != "s3" && c.Region != "" {
		writeError(w, 400, fmt.Errorf("unexpected account or region for the selected provider"))
		return
	}
	c.AuthMode = filenode.WorkloadIdentity
	if err := c.Validate(); err != nil {
		writeError(w, 400, err)
		return
	}
	if record.ExistingFiles && (record.TeamID == "" || c.Writable) {
		writeError(
			w,
			400,
			fmt.Errorf("existing files require a read-only connection assigned to one team"),
		)
		return
	}
	record.PlatformManaged = true
	if record.TeamID == "" {
		record.Default = true
	}
	if record.Disabled {
		record.Default = false
	}
	err = g.Directory.UpdateModule(r.Context(), "secrets", func(s *access.State) error {
		if s.PlatformRoles[actor] != "platform_admin" {
			return access.ErrForbidden
		}
		key := record.TeamID + "/" + id
		if record.TeamID != "" {
			found := false
			for _, o := range s.Orgs {
				if _, ok := o.Teams[record.TeamID]; ok {
					found = true
					break
				}
			}
			if !found {
				return access.ErrNotFound
			}
		}
		for k, other := range s.StorageConnections {
			if other.Connection.ID == id && (k != key || !other.PlatformManaged) {
				return &access.ValidationError{Message: "connection ownership cannot change"}
			}
			if k != key && !other.Disabled && !record.Disabled && other.PlatformManaged &&
				storageScopesOverlap(record, other) {
				return &access.ValidationError{
					Message: "this base path overlaps storage assigned to other teams; choose " +
						"a separate bucket or folder",
				}
			}
			if k != key && !other.Disabled && !record.Disabled && other.PlatformManaged &&
				other.TeamID == "" &&
				record.TeamID == "" {
				return &access.ValidationError{
					Message: "edit the existing default workflow storage location",
				}
			}
		}
		if _, ok := s.StorageConnections[key]; !ok && record.TeamID != "" {
			if err := access.CheckCredentialLimit(
				"RUNLOOM_MAX_STORAGE_CONNECTIONS_PER_TEAM",
				"storage connections",
				s.StorageConnections,
				func(saved access.StoredStorageConnection) bool {
					return saved.TeamID == record.TeamID
				},
			); err != nil {
				return err
			}
		}
		if record.Default {
			for k, other := range s.StorageConnections {
				if other.TeamID == record.TeamID && other.Default {
					other.Default = false
					s.StorageConnections[k] = other
				}
			}
		}
		if s.StorageConnections == nil {
			s.StorageConnections = map[string]access.StoredStorageConnection{}
		}
		s.StorageConnections[key] = record
		s.Events = append(
			s.Events,
			access.Event{
				Actor:     actor,
				Action:    "platform.storage.saved",
				Target:    key,
				CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
			},
		)
		return nil
	})
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
