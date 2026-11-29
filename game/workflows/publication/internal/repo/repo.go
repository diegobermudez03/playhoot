// Package repo is the persistence of making a game public: the frozen
// combinations, the offering the owner turns on and off, and the
// administrative block.
package repo

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// Repo reads and writes what publication needs.
type Repo struct {
	db *gorm.DB
}

// New constructs a Repo on db.
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// GetDB hands the handle transactions are opened on.
func (r *Repo) GetDB() *gorm.DB { return r.db }

// Game is the row every publication write locks first.
type Game struct {
	ID                   uint
	UUID                 string
	Name                 string
	Description          string
	OwnerUUID            string
	CategoryID           *uint
	ChosenVersionUUID    *string
	OfferedPublicationID *uint
	DiscoveryWithdrawnAt *time.Time
	BlockedAt            *time.Time
	BlockedReasonCode    *string
	PublishedAt          *time.Time
	DeletedAt            *time.Time
	CreatedAt            time.Time
}

const gameColumns = `id, uuid, name, description, owner_uuid, category_id, chosen_version_uuid,
	offered_publication_id, discovery_withdrawn_at, blocked_at, blocked_reason_code, published_at,
	deleted_at, created_at`

// LockGame locks gameUUID and returns it; a deleted game is returned too,
// because deleting is idempotent and a decision on a dead game is moot
// rather than missing.
func (r *Repo) LockGame(ctx context.Context, tx *gorm.DB, gameUUID string) (*Game, error) {
	var found []Game
	if err := tx.WithContext(ctx).Raw(`
		SELECT `+gameColumns+` FROM games WHERE uuid = ? FOR UPDATE
	`, gameUUID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("locking the game: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// LockGameByID locks the game a combination belongs to.
func (r *Repo) LockGameByID(ctx context.Context, tx *gorm.DB, gameID uint) (*Game, error) {
	var found []Game
	if err := tx.WithContext(ctx).Raw(`
		SELECT `+gameColumns+` FROM games WHERE id = ? FOR UPDATE
	`, gameID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("locking the game: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// FindGame reads gameUUID without locking it, deleted ones included.
func (r *Repo) FindGame(ctx context.Context, gameUUID string) (*Game, error) {
	var found []Game
	if err := r.db.WithContext(ctx).Raw(`SELECT `+gameColumns+` FROM games WHERE uuid = ?`, gameUUID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding the game: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// SearchGames finds games by uuid fragment, name or owner, newest first.
func (r *Repo) SearchGames(ctx context.Context, text string, ownerUUID string, limit int) ([]Game, error) {
	var found []Game
	if err := r.db.WithContext(ctx).Raw(`
		SELECT `+gameColumns+` FROM games
		WHERE (? = '' OR name ILIKE '%' || ? || '%')
			AND (? = '' OR owner_uuid::text = ?)
		ORDER BY id DESC LIMIT ?
	`, text, text, ownerUUID, ownerUUID, limit).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("searching games: %s", err)
	}
	return found, nil
}

// Publication is one frozen combination.
type Publication struct {
	ID                     uint
	UUID                   string
	GameID                 uint
	VersionUUID            string
	Status                 string
	CategoryID             *uint
	Academic               bool
	PrivateContentDeclared bool
	DecidedAt              *time.Time
	SubmittedAt            time.Time
	IdempotencyKey         string
}

const publicationColumns = `id, uuid, game_id, version_uuid, status, category_id, academic,
	private_content_declared, decided_at, submitted_at, idempotency_key`

// FindPublicationByKey returns the combination gameID froze under
// idempotencyKey, or nil.
func (r *Repo) FindPublicationByKey(ctx context.Context, tx *gorm.DB, gameID uint, idempotencyKey string) (*Publication, error) {
	return r.firstPublication(ctx, tx, `
		SELECT `+publicationColumns+` FROM game_publications WHERE game_id = ? AND idempotency_key = ?
	`, gameID, idempotencyKey)
}

// LockPublication locks publicationUUID and returns it, or nil.
func (r *Repo) LockPublication(ctx context.Context, tx *gorm.DB, publicationUUID string) (*Publication, error) {
	return r.firstPublication(ctx, tx, `
		SELECT `+publicationColumns+` FROM game_publications WHERE uuid = ? FOR UPDATE
	`, publicationUUID)
}

// FindSubmitted returns the combination gameID has waiting, or nil.
func (r *Repo) FindSubmitted(ctx context.Context, tx *gorm.DB, gameID uint, submitted string) (*Publication, error) {
	return r.firstPublication(ctx, tx, `
		SELECT `+publicationColumns+` FROM game_publications WHERE game_id = ? AND status = ? FOR UPDATE
	`, gameID, submitted)
}

func (r *Repo) firstPublication(ctx context.Context, tx *gorm.DB, query string, args ...any) (*Publication, error) {
	var found []Publication
	if err := tx.WithContext(ctx).Raw(query, args...).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding the publication: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// NewPublication is a combination as the request freezes it.
type NewPublication struct {
	UUID                   string
	GameID                 uint
	VersionUUID            string
	Status                 string
	Card                   []byte
	CategoryID             *uint
	Academic               bool
	PrivateContentDeclared bool
	Languages              []byte
	PlayersMin             int
	PlayersMax             int
	Devices                string
	GradeSupport           bool
	SubmittedAt            time.Time
	IdempotencyKey         string
	CreatedAt              time.Time
}

type publicationRow struct {
	ID                     uint `gorm:"primaryKey"`
	UUID                   string
	GameID                 uint
	VersionUUID            string
	Status                 string
	Card                   []byte `gorm:"type:jsonb"`
	CategoryID             *uint
	Academic               bool
	PrivateContentDeclared bool
	Languages              []byte `gorm:"type:jsonb"`
	PlayersMin             int
	PlayersMax             int
	Devices                string
	GradeSupport           bool
	SubmittedAt            time.Time
	IdempotencyKey         string
	CreatedAt              time.Time
}

func (publicationRow) TableName() string { return "game_publications" }

// CreatePublication freezes one combination and returns its id.
func (r *Repo) CreatePublication(ctx context.Context, tx *gorm.DB, publication NewPublication) (uint, error) {
	row := publicationRow{
		UUID: publication.UUID, GameID: publication.GameID, VersionUUID: publication.VersionUUID,
		Status: publication.Status, Card: publication.Card, CategoryID: publication.CategoryID,
		Academic: publication.Academic, PrivateContentDeclared: publication.PrivateContentDeclared,
		Languages: publication.Languages, PlayersMin: publication.PlayersMin, PlayersMax: publication.PlayersMax,
		Devices: publication.Devices, GradeSupport: publication.GradeSupport,
		SubmittedAt: publication.SubmittedAt, IdempotencyKey: publication.IdempotencyKey, CreatedAt: publication.CreatedAt,
	}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return 0, fmt.Errorf("freezing the publication: %s", err)
	}
	return row.ID, nil
}

// CopyWorkingTags freezes gameID's working tags into publicationID.
func (r *Repo) CopyWorkingTags(ctx context.Context, tx *gorm.DB, gameID uint, publicationID uint) error {
	if err := tx.WithContext(ctx).Exec(`
		INSERT INTO game_publication_tags (publication_id, tag_id)
		SELECT ?, tag_id FROM game_game_tags WHERE game_id = ?
	`, publicationID, gameID).Error; err != nil {
		return fmt.Errorf("freezing the publication tags: %s", err)
	}
	return nil
}

// ChangePublicationStatus moves publicationID from from to to; false means
// it was not in from any more. decidedBy and note are written only by a
// decision.
func (r *Repo) ChangePublicationStatus(ctx context.Context, tx *gorm.DB, publicationID uint, from string, to string, note string, decidedBy string, at time.Time) (bool, error) {
	var result *gorm.DB
	if decidedBy == "" {
		result = tx.WithContext(ctx).Exec(`
			UPDATE game_publications SET status = ?, decided_at = ? WHERE id = ? AND status = ?
		`, to, at, publicationID, from)
	} else {
		result = tx.WithContext(ctx).Exec(`
			UPDATE game_publications SET status = ?, note = ?, decided_by_user_uuid = ?, decided_at = ?
			WHERE id = ? AND status = ?
		`, to, note, decidedBy, at, publicationID, from)
	}
	if result.Error != nil {
		return false, fmt.Errorf("changing the publication status: %s", result.Error)
	}
	return result.RowsAffected == 1, nil
}

type publicationStatusChangeRow struct {
	ID                uint `gorm:"primaryKey"`
	PublicationID     uint
	FromStatus        *string
	ToStatus          string
	ChangedByUserUUID *string
	CreatedAt         time.Time
}

func (publicationStatusChangeRow) TableName() string { return "game_publication_status_changes" }

// RecordPublicationStatusChange appends one status a combination went
// through.
func (r *Repo) RecordPublicationStatusChange(ctx context.Context, tx *gorm.DB, publicationID uint, from string, to string, byUserUUID string, at time.Time) error {
	row := publicationStatusChangeRow{PublicationID: publicationID, ToStatus: to, CreatedAt: at}
	if from != "" {
		row.FromStatus = &from
	}
	if byUserUUID != "" {
		row.ChangedByUserUUID = &byUserUUID
	}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return fmt.Errorf("recording the publication status change: %s", err)
	}
	return nil
}

// ApplyApprovedCard lands an approved snapshot's classification on the
// game: the category it was reviewed with and the academic mark as
// reviewed.
func (r *Repo) ApplyApprovedCard(ctx context.Context, tx *gorm.DB, gameID uint, categoryID *uint, academic bool, at time.Time) error {
	if err := tx.WithContext(ctx).Exec(`
		UPDATE games SET category_id = ?, academic = ?, updated_at = ? WHERE id = ?
	`, categoryID, academic, at, gameID).Error; err != nil {
		return fmt.Errorf("applying the approved classification: %s", err)
	}
	return nil
}

// MarkFirstPublication writes gameID's first public moment once.
func (r *Repo) MarkFirstPublication(ctx context.Context, tx *gorm.DB, gameID uint, at time.Time) error {
	if err := tx.WithContext(ctx).Exec(`
		UPDATE games SET published_at = ?, updated_at = ? WHERE id = ? AND published_at IS NULL
	`, at, at, gameID).Error; err != nil {
		return fmt.Errorf("recording the first publication: %s", err)
	}
	return nil
}

// SetWithdrawn records whether the owner currently withdraws gameID from
// Discovery.
func (r *Repo) SetWithdrawn(ctx context.Context, tx *gorm.DB, gameID uint, withdrawnAt *time.Time, at time.Time) error {
	if err := tx.WithContext(ctx).Exec(`
		UPDATE games SET discovery_withdrawn_at = ?, updated_at = ? WHERE id = ?
	`, withdrawnAt, at, gameID).Error; err != nil {
		return fmt.Errorf("recording the offering: %s", err)
	}
	return nil
}

type offeringChangeRow struct {
	ID                uint `gorm:"primaryKey"`
	GameID            uint
	Offered           bool
	CreatedByUserUUID *string
	CreatedAt         time.Time
}

func (offeringChangeRow) TableName() string { return "game_offering_changes" }

// RecordOfferingChange appends one withdrawal or offer again.
func (r *Repo) RecordOfferingChange(ctx context.Context, tx *gorm.DB, gameID uint, offered bool, byUserUUID string, at time.Time) error {
	row := offeringChangeRow{GameID: gameID, Offered: offered, CreatedAt: at}
	if byUserUUID != "" {
		row.CreatedByUserUUID = &byUserUUID
	}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return fmt.Errorf("recording the offering change: %s", err)
	}
	return nil
}

// DeleteGame writes gameID's deletion once; false means it was already
// deleted.
func (r *Repo) DeleteGame(ctx context.Context, tx *gorm.DB, gameID uint, at time.Time) (bool, error) {
	result := tx.WithContext(ctx).Exec(`
		UPDATE games SET deleted_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL
	`, at, at, gameID)
	if result.Error != nil {
		return false, fmt.Errorf("deleting the game: %s", result.Error)
	}
	return result.RowsAffected == 1, nil
}

// SetBlocked records whether an administrative block is in force on gameID.
func (r *Repo) SetBlocked(ctx context.Context, tx *gorm.DB, gameID uint, blockedAt *time.Time, reasonCode *string, at time.Time) error {
	if err := tx.WithContext(ctx).Exec(`
		UPDATE games SET blocked_at = ?, blocked_reason_code = ?, updated_at = ? WHERE id = ?
	`, blockedAt, reasonCode, at, gameID).Error; err != nil {
		return fmt.Errorf("recording the block: %s", err)
	}
	return nil
}

type blockRow struct {
	ID          uint `gorm:"primaryKey"`
	GameID      uint
	Action      string
	ReasonCode  string
	MeasureUUID string
	CreatedAt   time.Time
}

func (blockRow) TableName() string { return "game_blocks" }

// FindBlockByMeasure returns the block row a measure already wrote, or nil.
func (r *Repo) FindBlockByMeasure(ctx context.Context, tx *gorm.DB, measureUUID string) (bool, error) {
	var ids []uint
	if err := tx.WithContext(ctx).Raw(`
		SELECT id FROM game_blocks WHERE measure_uuid = ?
	`, measureUUID).Scan(&ids).Error; err != nil {
		return false, fmt.Errorf("finding the executed measure: %s", err)
	}
	return len(ids) > 0, nil
}

// RecordBlock appends one block or unblock with the measure that ordered
// it.
func (r *Repo) RecordBlock(ctx context.Context, tx *gorm.DB, gameID uint, action string, reasonCode string, measureUUID string, at time.Time) error {
	row := blockRow{GameID: gameID, Action: action, ReasonCode: reasonCode, MeasureUUID: measureUUID, CreatedAt: at}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return fmt.Errorf("recording the block: %s", err)
	}
	return nil
}

// Image is one image of the working card, frozen into a snapshot by its
// object key.
type Image struct {
	Kind      string
	ObjectKey string
}

// FindActiveImages returns the images gameID's card shows, oldest first.
func (r *Repo) FindActiveImages(ctx context.Context, tx *gorm.DB, gameID uint) ([]Image, error) {
	var images []Image
	if err := tx.WithContext(ctx).Raw(`
		SELECT kind, object_key FROM game_card_images WHERE game_id = ? AND removed_at IS NULL ORDER BY id
	`, gameID).Scan(&images).Error; err != nil {
		return nil, fmt.Errorf("reading the card images: %s", err)
	}
	return images, nil
}

// Snapshot is one frozen combination with its game and category resolved.
type Snapshot struct {
	UUID         string
	GameUUID     string
	VersionUUID  string
	Status       string
	Card         []byte
	CategorySlug *string
	Academic     bool
	Languages    []byte
	PlayersMin   int
	PlayersMax   int
	Devices      string
	GradeSupport bool
	Note         *string
	SubmittedAt  time.Time
	DecidedAt    *time.Time
}

// FindSnapshots returns the combinations named by uuids, in no particular
// order.
func (r *Repo) FindSnapshots(ctx context.Context, uuids []string) ([]Snapshot, error) {
	if len(uuids) == 0 {
		return nil, nil
	}
	var found []Snapshot
	if err := r.db.WithContext(ctx).Raw(`
		SELECT p.uuid, g.uuid AS game_uuid, p.version_uuid, p.status, p.card, c.slug AS category_slug,
			p.academic, p.languages, p.players_min, p.players_max, p.devices, p.grade_support,
			p.note, p.submitted_at, p.decided_at
		FROM game_publications p
			JOIN games g ON g.id = p.game_id
			LEFT JOIN game_categories c ON c.id = p.category_id
		WHERE p.uuid IN ?
	`, uuids).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("reading the publication snapshots: %s", err)
	}
	return found, nil
}
