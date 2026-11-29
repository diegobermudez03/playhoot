// Package template holds the words the template permission is recorded
// with, so the row written and the row read never drift apart.
package template

// GrantAction is what one append-only grant row says its creator did.
type GrantAction string

const (
	// Enable is the creator allowing others to copy the game.
	Enable GrantAction = "enable"
	// Disable is the creator stopping new copies; the derivations already
	// made keep their permissions.
	Disable GrantAction = "disable"
)

// Action is Enable when enabled, Disable otherwise.
func Action(enabled bool) GrantAction {
	if enabled {
		return Enable
	}
	return Disable
}
