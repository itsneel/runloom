package store

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

var (
	ErrRetired        = errors.New("workflow is retired")
	ErrReleaseChanged = errors.New("refresh publish history before retiring the current releases")
)

// ParentReference identifies a saved draft (version zero) or published parent.
type ParentReference struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version int    `json:"version"`
}

// ParentReferences reports active workflows preventing child retirement.
type ParentReferences struct {
	Parents []ParentReference
}

// Retirement belongs to the workflow identity, independently of its snapshots.
func (s *projectStore) RetirePublished(ctx context.Context, id string, through int) error {
	if through < 0 || !projectDefinitionID.MatchString(id) {
		return ErrReleaseChanged
	}
	retired, err := s.Retirements(ctx)
	if err != nil {
		return err
	}
	if _, ok := retired[id]; ok {
		return nil
	}
	latest, err := s.getDefinition(id, nil)
	if through == 0 && errors.Is(err, ErrNotFound) {
		latest, err = s.getDefinition(id, &through)
	}
	if err != nil {
		return err
	}
	if latest.Version != through {
		return ErrReleaseChanged
	}
	parents := &ParentReferences{}
	err = s.visitDefinitions(ctx, func(d model.Definition) error {
		if _, inactive := retired[d.ID]; inactive || d.ID == id {
			return nil
		}
		found := false
		err := definition.VisitChildReferences(d, func(step *model.Step) error {
			found = found || step.DefinitionID == id
			return nil
		})
		if found {
			parents.Parents = append(
				parents.Parents,
				ParentReference{ID: d.ID, Name: d.Name, Version: d.Version},
			)
		}
		return err
	})
	if err != nil {
		return err
	}
	if len(parents.Parents) > 0 {
		sort.Slice(parents.Parents, func(i, j int) bool {
			a, b := parents.Parents[i], parents.Parents[j]
			if a.ID == b.ID {
				return a.Version < b.Version
			}
			return a.ID < b.ID
		})
		return parents
	}
	return s.updateScope(ctx, "retirements", func(c *ProjectCatalog) error {
		if c.Retirements == nil {
			c.Retirements = make(map[string]time.Time)
		}
		if _, ok := c.Retirements[id]; !ok {
			c.Retirements[id] = time.Now().UTC()
			if c.PendingSchedulePauses == nil {
				c.PendingSchedulePauses = make(map[string]bool)
			}
			c.PendingSchedulePauses[id] = true
		}
		return nil
	})
}

func (s *projectStore) Retirements(ctx context.Context) (map[string]time.Time, error) {
	c, _, err := s.read(ctx, "retirements")
	return c.Retirements, err
}

func (s *projectStore) CompleteSchedulePauses(ctx context.Context, id string) error {
	return s.updateScope(
		ctx,
		"retirements",
		func(c *ProjectCatalog) error { delete(c.PendingSchedulePauses, id); return nil },
	)
}

func (s *projectStore) markRetired(items []Summary) ([]Summary, error) {
	c, _, err := s.read(context.Background(), "retirements")
	if err != nil {
		return nil, err
	}
	for i := range items {
		_, items[i].Retired = c.Retirements[items[i].ID]
		items[i].SchedulePausePending = c.PendingSchedulePauses[items[i].ID]
	}
	return items, nil
}

// Definition writers reserve the workflow before this read. Retirement takes
// the same reservation, so a stale session cannot write after retirement.
func (s *projectStore) requireActive(ctx context.Context, ids ...string) error {
	retired, err := s.Retirements(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, found := retired[id]; found {
			return ErrRetired
		}
	}
	return nil
}

func (*ParentReferences) Error() string {
	return "Active workflows still reference this workflow. " +
		"Remove draft references or retire the affected parents first."
}
