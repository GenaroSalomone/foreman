package mux

// Presence is a multiplexer observation, not an inference from an empty string.
type Presence uint8

const (
	Unreadable Presence = iota
	Absent
	Present
)

// Find looks for a pane or terminal in a list. Only a list that answered
// can establish absence: a failed command may have printed part of one.
func Find[T any](list []T, answered bool, match func(T) bool) Presence {
	if !answered {
		return Unreadable
	}
	for _, row := range list {
		if match(row) {
			return Present
		}
	}
	return Absent
}
