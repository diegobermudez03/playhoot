// Package reviewqueue is the administrator's view of the publication
// review queue: each waiting or decided task beside the exact combination
// it is about and the state of the game it belongs to.
package reviewqueue

import (
	"context"
	"fmt"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/moderation"
)

// reviews is Moderation's queue read.
type reviews interface {
	ListPendingReviews(ctx context.Context, limit int) (moderation.ReviewPage, error)
	ListDecidedReviews(ctx context.Context, before int64, limit int) (moderation.ReviewPage, error)
}

// games is Game Management's administrative read of a game and of the
// frozen combinations a review decides on.
type games interface {
	ReadSnapshots(ctx context.Context, publicationUUIDs []string) ([]game.PublicationSnapshot, error)
	FindGameForAdmin(ctx context.Context, gameUUID string) (*game.AdminGame, error)
}

// Entry is one task of the queue with what a reviewer needs to decide it.
type Entry struct {
	Task moderation.ReviewTask
	// Snapshot is the exact combination submitted; nil when Game
	// Management cannot be read for it.
	Snapshot *game.PublicationSnapshot
	// Game is the game's state now, which may have moved on since the
	// request: a deleted or blocked game makes the task moot.
	Game *game.AdminGame
	// Moot says the decision would change nothing, because the game died
	// or was blocked while the request waited.
	Moot bool
}

// Page is one page of the queue.
type Page struct {
	Entries    []Entry
	NextBefore int64
}

// Reader composes the queue.
type Reader struct {
	reviews reviews
	games   games
}

// New constructs a Reader.
func New(reviews reviews, games games) *Reader {
	return &Reader{reviews: reviews, games: games}
}

// ReadQueue returns the tasks waiting for a decision, oldest first, or the
// decided history when decided is set; before pages further back through
// the history.
func (r *Reader) ReadQueue(ctx context.Context, decided bool, before int64, limit int) (Page, error) {
	var page moderation.ReviewPage
	var err error
	if decided {
		page, err = r.reviews.ListDecidedReviews(ctx, before, limit)
	} else {
		page, err = r.reviews.ListPendingReviews(ctx, limit)
	}
	if err != nil {
		return Page{}, fmt.Errorf("reading the review queue: %s", err)
	}
	publications := make([]string, 0, len(page.Tasks))
	for _, task := range page.Tasks {
		publications = append(publications, task.PublicationUUID)
	}
	snapshots, err := r.games.ReadSnapshots(ctx, publications)
	if err != nil {
		return Page{}, fmt.Errorf("reading the submitted combinations: %s", err)
	}
	byUUID := make(map[string]game.PublicationSnapshot, len(snapshots))
	for _, snapshot := range snapshots {
		byUUID[snapshot.UUID] = snapshot
	}
	entries := make([]Entry, 0, len(page.Tasks))
	for _, task := range page.Tasks {
		entry := Entry{Task: task}
		if snapshot, ok := byUUID[task.PublicationUUID]; ok {
			entry.Snapshot = &snapshot
		}
		found, err := r.games.FindGameForAdmin(ctx, task.GameUUID)
		if err != nil {
			return Page{}, fmt.Errorf("reading the judged game: %s", err)
		}
		entry.Game = found
		entry.Moot = found == nil || found.DeletedAt != nil || found.BlockedAt != nil
		entries = append(entries, entry)
	}
	return Page{Entries: entries, NextBefore: page.NextBefore}, nil
}
