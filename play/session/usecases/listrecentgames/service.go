// Package listrecentgames answers the games a person recently played or
// hosted, for Discovery's "recently played" section. It answers identifiers
// only: whether a game may still be shown is Game Management's to say, and
// the composed read joins the cards.
package listrecentgames

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/logging"
)

// MaxGames is how many games the section answers.
const MaxGames = 12

// Service reads what a person recently played.
type Service struct {
	db *gorm.DB
}

// New constructs a Service on db.
func New(db *gorm.DB) *Service { return &Service{db: db} }

// ListRecentGames returns the distinct games userUUID took part in, newest
// first. Any signed identity counts, guests included.
func (s *Service) ListRecentGames(ctx context.Context, userUUID string) ([]string, error) {
	defer logging.Step(ctx, "session.list_recent_games").Close()

	parsed, err := uuid.Parse(userUUID)
	if err != nil {
		return []string{}, nil
	}
	var found []struct{ GameUUID string }
	if err := s.db.WithContext(ctx).Raw(`
		SELECT g.game_uuid, MAX(s.id) AS last_session
		FROM play_session_participants p
		JOIN play_sessions s ON s.id = p.session_id
		JOIN play_game_versions v ON v.id = s.game_version_id
		JOIN play_games g ON g.id = v.game_id
		WHERE p.user_uuid = ?
		GROUP BY g.game_uuid
		ORDER BY last_session DESC
		LIMIT ?
	`, parsed.String(), MaxGames).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("reading the recently played games: %s", err)
	}
	games := make([]string, 0, len(found))
	for _, one := range found {
		games = append(games, one.GameUUID)
	}
	logging.LogFields(ctx, logging.Field("recent_games", len(games)))
	return games, nil
}
