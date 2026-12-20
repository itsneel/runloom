package access

import (
	"fmt"

	"github.com/itsneel/runloom/workflows/internal/config"
)

// CheckCredentialLimit runs inside the directory update so competing creates count the same
// revision.
func CheckCredentialLimit[T any](
	setting, resource string,
	records map[string]T,
	counts func(T) bool,
) error {
	limit, err := config.TeamLimit(setting)
	if err != nil {
		return err
	}
	if len(records) < limit {
		return nil
	}
	count := 0
	for _, record := range records {
		if counts(record) {
			count++
			if count >= limit {
				return &ValidationError{
					Message: fmt.Sprintf("team limit reached for %s (%d)", resource, limit),
				}
			}
		}
	}
	return nil
}
