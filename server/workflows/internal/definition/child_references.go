package definition

import (
	"fmt"

	"github.com/itsneel/runloom/workflows/internal/model"
)

// VisitChildReferences includes nested action paths and independent signal handlers.
func VisitChildReferences(d model.Definition, visit func(*model.Step) error) error {
	var walk func([]model.Step) error
	walk = func(steps []model.Step) error {
		for i := range steps {
			step := &steps[i]
			if step.Type == "subworkflow" {
				if err := visit(step); err != nil {
					return err
				}
			}
			if err := walk(step.Then); err != nil {
				return err
			}
			if err := walk(step.Else); err != nil {
				return err
			}
			for _, branch := range step.Branches {
				if err := walk(branch.Steps); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(d.Steps); err != nil {
		return err
	}
	for _, handler := range d.SignalHandlers {
		if err := walk(handler.Steps); err != nil {
			return err
		}
	}
	return nil
}

func Normalize(d model.Definition) (model.Definition, error) {
	d, err := NormalizeDraftSnapshot(d)
	if err != nil {
		return d, err
	}
	return d, VisitChildReferences(d, func(step *model.Step) error {
		if step.Version == 0 {
			return fmt.Errorf("subworkflow %s requires a published version", step.DefinitionID)
		}
		return nil
	})
}
