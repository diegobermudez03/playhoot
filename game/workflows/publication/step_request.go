package publication

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	internalrepo "github.com/diegobermudez03/playhoot/game/workflows/publication/internal/repo"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/utils"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

// cardSnapshot is the public card exactly as it was submitted. Images are
// kept by object key: the snapshot must survive the working card changing.
type cardSnapshot struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Logo        string   `json:"logo"`
	Photos      []string `json:"photos"`
}

// RequestPublication freezes the working card, the named version and the
// assets into one combination and leaves it waiting for review. Nothing
// public changes here: while the request waits, Discovery keeps showing
// whatever was approved before. A newer request supersedes the one waiting.
func (m *Manager) RequestPublication(ctx context.Context, request game.PublicationRequest) (game.RequestedPublication, error) {
	defer logging.Step(ctx, "game.request_publication").Close()

	owner, err := uuid.Parse(request.OwnerUUID)
	if err != nil {
		return notFoundRequest(ctx), nil
	}
	parsedGame, err := uuid.Parse(request.GameUUID)
	if err != nil {
		return notFoundRequest(ctx), nil
	}
	version, err := uuid.Parse(request.VersionUUID)
	if err != nil {
		return game.RequestedPublication{}, fmt.Errorf("the version is not a valid UUID")
	}
	if request.IdempotencyKey == "" {
		return game.RequestedPublication{}, fmt.Errorf("a publication request needs an idempotency key")
	}
	request.OwnerUUID, request.GameUUID, request.VersionUUID = owner.String(), parsedGame.String(), version.String()
	requested, err := utils.RunInDBTransaction(ctx, m.repo, func(ctx context.Context, tx *gorm.DB) (game.RequestedPublication, error) {
		return m.requestInTx(ctx, tx, request)
	})
	if err != nil {
		return game.RequestedPublication{}, err
	}
	publicationRequestsTotal.Inc(ctx, requestOutcomeLabel.Value(string(requested.Outcome)))
	logging.LogFields(ctx, logging.Field("publication_request_outcome", string(requested.Outcome)))
	return requested, nil
}

func (m *Manager) requestInTx(ctx context.Context, tx *gorm.DB, request game.PublicationRequest) (game.RequestedPublication, error) {
	owned, err := m.repo.LockGame(ctx, tx, request.GameUUID)
	if err != nil {
		return game.RequestedPublication{}, err
	}
	if owned == nil || owned.DeletedAt != nil || owned.OwnerUUID != request.OwnerUUID {
		return game.RequestedPublication{Outcome: game.PublicationRequestNotFound}, nil
	}
	existing, err := m.repo.FindPublicationByKey(ctx, tx, owned.ID, request.IdempotencyKey)
	if err != nil {
		return game.RequestedPublication{}, err
	}
	if existing != nil {
		if existing.VersionUUID != request.VersionUUID {
			return game.RequestedPublication{}, fmt.Errorf("publication key: %w", game.ErrIdempotencyConflict)
		}
		return game.RequestedPublication{Outcome: game.PublicationRequestRepeated, UUID: existing.UUID, OwnerUUID: owned.OwnerUUID}, nil
	}
	if owned.BlockedAt != nil {
		return game.RequestedPublication{Outcome: game.PublicationBlocked}, nil
	}
	// A creator who says the game carries private content keeps it
	// playable privately; it is never offered to anyone else.
	if request.PrivateContentDeclared {
		return game.RequestedPublication{Outcome: game.PublicationPrivateContent}, nil
	}
	if owned.CategoryID == nil {
		return game.RequestedPublication{Outcome: game.PublicationCategoryRequired}, nil
	}

	at := m.now().UTC().Truncate(time.Microsecond)
	superseded := ""
	waiting, err := m.repo.FindSubmitted(ctx, tx, owned.ID, string(game.PublicationSubmitted))
	if err != nil {
		return game.RequestedPublication{}, err
	}
	if waiting != nil {
		if err := m.movePublication(ctx, tx, waiting.ID, game.PublicationSubmitted, game.PublicationSuperseded, "", "", at); err != nil {
			return game.RequestedPublication{}, err
		}
		superseded = waiting.UUID
	}
	card, err := m.snapshotCard(ctx, tx, *owned)
	if err != nil {
		return game.RequestedPublication{}, err
	}
	languages, err := json.Marshal(request.Facts.Languages)
	if err != nil {
		return game.RequestedPublication{}, fmt.Errorf("encoding the version languages: %s", err)
	}
	frozen := internalrepo.NewPublication{
		UUID: m.newUUID(), GameID: owned.ID, VersionUUID: request.VersionUUID, Status: string(game.PublicationSubmitted),
		Card: card, CategoryID: owned.CategoryID, Academic: request.Academic, PrivateContentDeclared: false,
		Languages: languages, PlayersMin: request.Facts.MinPlayers, PlayersMax: request.Facts.MaxPlayers,
		Devices: request.Facts.Devices, GradeSupport: request.Facts.GradesSupported,
		SubmittedAt: at, IdempotencyKey: request.IdempotencyKey, CreatedAt: at,
	}
	id, err := m.repo.CreatePublication(ctx, tx, frozen)
	if err != nil {
		return game.RequestedPublication{}, err
	}
	if err := m.repo.CopyWorkingTags(ctx, tx, owned.ID, id); err != nil {
		return game.RequestedPublication{}, err
	}
	if err := m.repo.RecordPublicationStatusChange(ctx, tx, id, "", string(game.PublicationSubmitted), owned.OwnerUUID, at); err != nil {
		return game.RequestedPublication{}, err
	}
	event := game.PublicationRequestedEvent(owned.OwnerUUID, owned.UUID, frozen.UUID, at)
	if err := m.queue.Enqueue(tx, txqueue.TypeAnalyticsEvent, event, time.Time{}, event.IdempotencyKey); err != nil {
		return game.RequestedPublication{}, fmt.Errorf("leaving the publication request event: %s", err)
	}
	return game.RequestedPublication{
		Outcome: game.PublicationRequested, UUID: frozen.UUID, OwnerUUID: owned.OwnerUUID, SupersededUUID: superseded,
	}, nil
}

// snapshotCard freezes the working card's text and images by object key.
func (m *Manager) snapshotCard(ctx context.Context, tx *gorm.DB, owned internalrepo.Game) ([]byte, error) {
	images, err := m.repo.FindActiveImages(ctx, tx, owned.ID)
	if err != nil {
		return nil, err
	}
	snapshot := cardSnapshot{Name: owned.Name, Description: owned.Description, Photos: []string{}}
	for _, image := range images {
		if image.Kind == string(game.CardLogo) {
			snapshot.Logo = image.ObjectKey
			continue
		}
		snapshot.Photos = append(snapshot.Photos, image.ObjectKey)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("encoding the card snapshot: %s", err)
	}
	return encoded, nil
}

// movePublication changes a combination's status and appends the history
// row that says so.
func (m *Manager) movePublication(ctx context.Context, tx *gorm.DB, publicationID uint, from game.PublicationStatus, to game.PublicationStatus, note string, byUserUUID string, at time.Time) error {
	moved, err := m.repo.ChangePublicationStatus(ctx, tx, publicationID, string(from), string(to), note, byUserUUID, at)
	if err != nil || !moved {
		return err
	}
	return m.repo.RecordPublicationStatusChange(ctx, tx, publicationID, string(from), string(to), byUserUUID, at)
}

func notFoundRequest(ctx context.Context) game.RequestedPublication {
	logging.LogFields(ctx, logging.Field("publication_request_outcome", string(game.PublicationRequestNotFound)))
	return game.RequestedPublication{Outcome: game.PublicationRequestNotFound}
}
