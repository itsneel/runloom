package api

// Counts only: even arbitrary JSON keys can contain private customer data.
type inputChanges struct {
	Added   int `json:"added"`
	Changed int `json:"changed"`
	Removed int `json:"removed"`
}

func compareInputs(original, replacement map[string]any) *inputChanges {
	result := new(inputChanges)
	for key, value := range original {
		if next, exists := replacement[key]; !exists {
			result.Removed++
		} else if recoveryHash(value) != recoveryHash(next) {
			result.Changed++
		}
	}
	for key := range replacement {
		if _, exists := original[key]; !exists {
			result.Added++
		}
	}
	return result
}

func inputDigest(preview string, input map[string]any) string {
	return recoveryHash([]any{preview, input})
}
