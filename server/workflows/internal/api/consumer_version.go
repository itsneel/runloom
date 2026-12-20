package api

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/itsneel/runloom/workflows/internal/consumer"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

// Keep the selector separate from the number admitted for an execution.
// The request fingerprint must survive publication and preserve the encoding
// of numeric requests made by earlier versions of the API.
type consumerStartVersion struct {
	number int
	latest bool
}

func (v *consumerStartVersion) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var alias string
		if err := json.Unmarshal(data, &alias); err != nil || alias != "latest" {
			return errors.New("unknown workflow version alias")
		}
		*v = consumerStartVersion{latest: true}
		return nil
	}
	var number int
	if err := json.Unmarshal(data, &number); err != nil || number < 0 {
		return errors.New("invalid workflow version")
	}
	*v = consumerStartVersion{number: number}
	return nil
}

func (v consumerStartVersion) MarshalJSON() ([]byte, error) {
	if v.latest {
		return json.Marshal("latest")
	}
	return json.Marshal(v.number)
}

func (v consumerStartVersion) allowed(a consumer.Account, id string) bool {
	if !v.latest {
		_, ok := a.Grant(id, v.number)
		return ok
	}
	// Check workflow visibility before looking up the team's newest publication.
	return id != "" &&
		(a.AllWorkflows || slices.ContainsFunc(a.Grants, func(g consumer.Grant) bool {
			return g.DefinitionID == id && slices.ContainsFunc(g.Versions, func(n int) bool {
				return n > 0
			})
		}))
}

// Resolve against the catalog, never the subset of versions in a grant.
func (s *Server) latestPublication(id string) (model.Definition, error) {
	published, err := s.modules.Catalog.Get(id, nil)
	if errors.Is(err, store.ErrNotFound) || (err == nil && published.Version < 1) {
		return model.Definition{}, cerror(404, "not_found", "No published workflow version found.")
	}
	return published, err
}
