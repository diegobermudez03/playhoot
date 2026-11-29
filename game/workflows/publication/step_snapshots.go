package publication

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
)

// ReadSnapshots returns the frozen combinations named by publicationUUIDs,
// each exactly as it was submitted: the card text and image keys, the
// classification and the version facts copied at the time.
func (m *Manager) ReadSnapshots(ctx context.Context, publicationUUIDs []string) ([]game.PublicationSnapshot, error) {
	defer logging.Step(ctx, "game.read_publication_snapshots").Close()

	wanted := make([]string, 0, len(publicationUUIDs))
	for _, raw := range publicationUUIDs {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			continue
		}
		wanted = append(wanted, parsed.String())
	}
	found, err := m.repo.FindSnapshots(ctx, wanted)
	if err != nil {
		return nil, err
	}
	answer := make([]game.PublicationSnapshot, 0, len(found))
	for _, one := range found {
		snapshot := game.PublicationSnapshot{
			UUID: one.UUID, GameUUID: one.GameUUID, VersionUUID: one.VersionUUID,
			Status: game.PublicationStatus(one.Status), Academic: one.Academic,
			Facts: game.VersionFacts{
				MinPlayers: one.PlayersMin, MaxPlayers: one.PlayersMax,
				Devices: one.Devices, GradesSupported: one.GradeSupport,
			},
			SubmittedAt: one.SubmittedAt, DecidedAt: one.DecidedAt,
		}
		var card cardSnapshot
		if err := json.Unmarshal(one.Card, &card); err == nil {
			snapshot.Name, snapshot.Description = card.Name, card.Description
			snapshot.LogoObjectKey, snapshot.PhotoObjectKeys = card.Logo, card.Photos
		}
		if len(one.Languages) > 0 {
			_ = json.Unmarshal(one.Languages, &snapshot.Facts.Languages)
		}
		if one.CategorySlug != nil {
			snapshot.CategorySlug = *one.CategorySlug
		}
		if one.Note != nil {
			snapshot.Note = *one.Note
		}
		answer = append(answer, snapshot)
	}
	return answer, nil
}
