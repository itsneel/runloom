package model

import (
	"fmt"
	"slices"
	"strings"
)

// ReviewForm is opt-in. A nil form keeps the original approval submission contract.
type ReviewForm struct {
	Mode       string           `json:"mode"`
	Sections   []string         `json:"sections,omitempty"`
	ReasonOn   []string         `json:"reason_on,omitempty"`
	UploadWhen *ReviewCondition `json:"upload_when,omitempty"`
}

type ReviewCondition struct {
	Field string `json:"field"`
	Test  string `json:"test"`
}

func (f *ReviewForm) Action() string {
	if f == nil {
		return "approve"
	}
	switch f.Mode {
	case "approval":
		return "approve"
	case "input":
		return "submit"
	case "verify":
		return "confirm"
	case "file":
		return "submit_file"
	}
	return ""
}

func ValidateReviewForm(s Step) error {
	fields, form := s.ReviewFields, s.ReviewForm
	if err := ValidateReviewFields(fields, s.ReviewGroup); err != nil {
		return err
	}
	if form == nil {
		for _, f := range fields {
			if f.Section != "" || f.Optional || f.ReadOnly || f.When != nil || len(f.Choices) > 0 ||
				f.Type == "choice" ||
				f.Type == "multiline" {
				return fmt.Errorf("field %s requires a review form", f.Key)
			}
		}
		return nil
	}
	if s.ReviewGroup == "" || form.Action() == "" {
		return fmt.Errorf("human review requires a mode and review group")
	}
	if form.Mode == "file" && s.ReviewUpload == nil ||
		form.UploadWhen != nil && (s.ReviewUpload == nil || form.Mode == "file") {
		return fmt.Errorf("invalid upload requirement for review mode")
	}
	if (form.Mode == "input" || form.Mode == "verify") && len(fields) == 0 {
		return fmt.Errorf("review mode requires fields")
	}
	if len(form.Sections) > 16 {
		return fmt.Errorf("too many review sections")
	}
	for i, title := range form.Sections {
		if strings.TrimSpace(title) == "" || len(title) > 80 ||
			slices.Contains(form.Sections[:i], title) {
			return fmt.Errorf("invalid or duplicate review section")
		}
	}
	for i, action := range form.ReasonOn {
		if action != form.Action() && !(form.Mode == "approval" && action == "reject") ||
			slices.Contains(form.ReasonOn[:i], action) {
			return fmt.Errorf("invalid review reason action")
		}
	}
	controllers := map[string]ReviewField{}
	validateWhen := func(c *ReviewCondition) error {
		if c == nil {
			return nil
		}
		f, ok := controllers[c.Field]
		if !ok || c.Test != "checked" && c.Test != "changed" ||
			c.Test == "checked" && f.Type != "boolean" ||
			c.Test == "changed" && f.Source == "" {
			return fmt.Errorf(
				"invalid review condition on %q: choose an earlier unconditional field",
				c.Field,
			)
		}
		return nil
	}
	for _, f := range fields {
		if f.Section != "" && !slices.Contains(form.Sections, f.Section) ||
			f.ReadOnly && f.Source == "" {
			return fmt.Errorf("invalid section or missing read-only source for %s", f.Key)
		}
		if (f.Type == "choice") != (len(f.Choices) > 0) || len(f.Choices) > 32 {
			return fmt.Errorf("invalid choices for %s", f.Key)
		}
		for i, v := range f.Choices {
			if strings.TrimSpace(v) == "" || len(v) > 120 || slices.Contains(f.Choices[:i], v) {
				return fmt.Errorf("invalid choice for %s", f.Key)
			}
		}
		if err := validateWhen(f.When); err != nil {
			return err
		}
		if f.When == nil {
			controllers[f.Key] = f
		}
	}
	return validateWhen(form.UploadWhen)
}
