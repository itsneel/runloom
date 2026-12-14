package model

import (
	"bytes"
	"encoding/json"
	"errors"
)

// UnmarshalJSON keeps an omitted wait eligible for the zero default while
// rejecting explicit null before it becomes indistinguishable from omission.
func (r *Repeat) UnmarshalJSON(data []byte) error {
	type repeat Repeat
	var wire struct {
		repeat
		WaitSeconds json.RawMessage `json:"wait_seconds"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return err
	}
	if wire.WaitSeconds != nil {
		if err := json.Unmarshal(wire.WaitSeconds, &wire.repeat.WaitSeconds); err != nil {
			return err
		}
		if wire.repeat.WaitSeconds == nil {
			return errors.New("repeat.wait_seconds cannot be null. Omit it for no delay")
		}
	}
	*r = Repeat(wire.repeat)
	return nil
}
