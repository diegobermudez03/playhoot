// Package offering holds the one rule that decides which approved
// combination Discovery shows for a game. Every write that can change the
// answer — a review decision, a version choice, a withdrawal, a block —
// goes through it, so they cannot drift apart.
package offering

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// approved is the status a combination Discovery may show carries.
const approved = "APPROVED"

// Recompute points gameID at the approved combination Discovery should
// show and returns it: the chosen version's own approval when it has one,
// otherwise the latest approved combination, so a version still under
// review keeps the previously approved one public. Nothing approved leaves
// the game out of Discovery without touching any approval record.
func Recompute(ctx context.Context, tx *gorm.DB, gameID uint, chosenVersionUUID *string, at time.Time) (*uint, error) {
	chosen := ""
	if chosenVersionUUID != nil {
		chosen = *chosenVersionUUID
	}
	var ids []uint
	if err := tx.WithContext(ctx).Raw(`
		SELECT id FROM game_publications
		WHERE game_id = ? AND status = ?
		ORDER BY (version_uuid::text = ?) DESC, decided_at DESC NULLS LAST, id DESC
		LIMIT 1
	`, gameID, approved, chosen).Scan(&ids).Error; err != nil {
		return nil, fmt.Errorf("finding the approved combination to offer: %s", err)
	}
	var offered *uint
	if len(ids) == 1 {
		offered = &ids[0]
	}
	if err := tx.WithContext(ctx).Exec(`
		UPDATE games SET offered_publication_id = ?, updated_at = ? WHERE id = ?
	`, offered, at, gameID).Error; err != nil {
		return nil, fmt.Errorf("recording the offered combination: %s", err)
	}
	return offered, nil
}
