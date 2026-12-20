package filenode

import (
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"github.com/itsneel/runloom/workflows/internal/config"
)

const WorkloadIdentity = "workload_identity"

type identityGrant struct {
	Team      string `json:"team"`
	Provider  string `json:"provider"`
	Container string `json:"container"`
	Account   string `json:"account"`
	Region    string `json:"region"`
	BasePath  string `json:"basePath"`
	Writable  bool   `json:"writable"`
}

// AuthorizeIdentity checks the operator's grant at save time and again on every
// operation, including probes and downloads of files from older runs.
func (c Connection) AuthorizeIdentity(team string) error {
	if c.managedTeam != "" {
		if c.managedTeam != team {
			return errIdentityGrant
		}
		return nil
	}
	if c.AuthMode != WorkloadIdentity {
		return nil
	}
	var grants []identityGrant
	raw := config.Value("RUNLOOM_STORAGE_IDENTITY_GRANTS")
	if raw != "" && json.Unmarshal([]byte(raw), &grants) != nil {
		return errors.New("invalid storage identity grants configuration")
	}
	for _, g := range grants {
		if team == "" || team != g.Team || c.Provider != g.Provider || c.Container != g.Container ||
			c.Account != g.Account ||
			c.Region != g.Region ||
			(c.Writable && !g.Writable) {
			continue
		}
		if g.BasePath == "/" {
			return nil
		}
		base := strings.Trim(g.BasePath, "/")
		if fs.ValidPath(base) && base != "." &&
			(c.Prefix == base || strings.HasPrefix(c.Prefix, base+"/")) {
			return nil
		}
	}
	return errIdentityGrant
}
