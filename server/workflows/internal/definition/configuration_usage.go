package definition

import (
	"slices"
	"strings"

	"github.com/example/runloom/workflows/internal/model"
)

// A whole-environment mapping consumes every key, including optional values.
func UsesEnvironmentVariable(d model.Definition, name string) bool {
	req := EnvironmentRequest(d, nil)
	if req == nil {
		return false
	}
	uses := func(path string) bool {
		key, _, _ := strings.Cut(strings.TrimPrefix(path, "env."), ".")
		return path == "env" || key == name
	}
	return slices.ContainsFunc(req.Paths, uses) || slices.ContainsFunc(req.OptionalPaths, uses)
}

func UsesSecret(d model.Definition, name string) bool {
	return stepsUseSecret(model.ExecutionSteps(d), name)
}

func stepsUseSecret(steps []model.Step, name string) bool {
	for _, step := range steps {
		if step.Integration != nil && step.Integration.Secret == name {
			return true
		}
		if step.HTTP != nil {
			for _, header := range step.HTTP.SecretHeaders {
				if header.Secret == name {
					return true
				}
			}
		}
		if stepsUseSecret(step.Then, name) || stepsUseSecret(step.Else, name) {
			return true
		}
		for _, branch := range step.Branches {
			if stepsUseSecret(branch.Steps, name) {
				return true
			}
		}
	}
	return false
}
