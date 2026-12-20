package model

import "testing"

func TestReviewFormModes(t *testing.T) {
	for _, mode := range []string{"approval", "input", "verify", "file"} {
		step := Step{
			ReviewGroup: "finance",
			ReviewForm:  &ReviewForm{Mode: mode, Sections: []string{"Invoice"}},
			ReviewFields: []ReviewField{
				{
					Key:     "amount",
					Label:   "Total",
					Type:    "number",
					Source:  "${input.total}",
					Section: "Invoice",
				},
				{
					Key:   "comment",
					Label: "Reason",
					Type:  "multiline",
					When:  &ReviewCondition{Field: "amount", Test: "changed"},
				},
			},
			ReviewUpload: &ReviewUpload{Extensions: []string{".pdf"}},
		}
		if err := ValidateReviewForm(step); err != nil {
			t.Fatal(mode, err)
		}
		step.ReviewFields[1].When.Field = "comment"
		if ValidateReviewForm(step) == nil {
			t.Fatal("accepted self-reference")
		}
		step.ReviewFields[1].Key = "amount"
		if ValidateReviewForm(step) == nil {
			t.Fatal("accepted duplicate key")
		}
	}
}
