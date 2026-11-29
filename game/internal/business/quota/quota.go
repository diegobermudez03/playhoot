// Package quota is the pure rule that decides whether one more game may be
// created: the stricter of the capacities the plan passes in and the ones
// Game Management keeps for itself, against what the owner already uses.
package quota

import "github.com/diegobermudez03/playhoot/game"

// Own are the limits Game Management applies whatever the plan says. They
// exist so a broken or generous plan answer cannot turn one account into an
// unbounded writer of rows.
var Own = game.Capacities{SavedGames: 500, CreationsPerWindow: 200, WindowDays: 30}

// Effective is the stricter of received and Own for each capacity. A
// received value of zero or less means the plan sets none, so Own answers.
func Effective(received game.Capacities) game.Capacities {
	effective := Own
	if received.SavedGames > 0 && received.SavedGames < effective.SavedGames {
		effective.SavedGames = received.SavedGames
	}
	if received.CreationsPerWindow > 0 && received.CreationsPerWindow < effective.CreationsPerWindow {
		effective.CreationsPerWindow = received.CreationsPerWindow
	}
	// A shorter window counts fewer creations, so the stricter one is the
	// longer: a creation stops counting later.
	if received.WindowDays > effective.WindowDays {
		effective.WindowDays = received.WindowDays
	}
	return effective
}

// Refusal is what the counts decided: nil when one more game may be
// created, otherwise the error the caller answers with.
func Refusal(effective game.Capacities, heldGames int, creationsInWindow int) error {
	if heldGames >= effective.SavedGames {
		return game.ErrGameLimitReached
	}
	if creationsInWindow >= effective.CreationsPerWindow {
		return game.ErrCreationLimitReached
	}
	return nil
}
