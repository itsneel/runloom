package api

import (
	"errors"
	"net/http"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

// Development may use an explicit draft (0), or the first pending release of a
// never-published child. Missing pins on previously published workflows stay errors.
func (s *Server) draftChildLookup(
	r *http.Request,
	reserve func(string) error,
) func(string, *int) (model.Definition, error) {
	return func(id string, v *int) (model.Definition, error) {
		if *v != 0 {
			value, err := s.modules.Catalog.Get(id, v)
			if *v != 1 || !errors.Is(err, store.ErrNotFound) {
				return value, err
			}
			_, latestErr := s.modules.Catalog.Get(id, nil)
			if latestErr == nil {
				return value, err
			}
			if !errors.Is(latestErr, store.ErrNotFound) {
				return value, latestErr
			}
		}
		if reserve != nil {
			if err := reserve(id); err != nil {
				return model.Definition{}, err
			}
			if *v == 1 {
				value, err := s.modules.Catalog.Get(id, v)
				if !errors.Is(err, store.ErrNotFound) {
					return value, err
				}
			}
		}
		zero := 0
		d, err := s.modules.Catalog.Get(id, &zero)
		if err != nil {
			return d, err
		}
		return s.hydratePrompts(r, d)
	}
}
