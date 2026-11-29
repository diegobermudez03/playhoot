// Package repo is gamecard's narrow persistence layer. It reports persisted
// facts and performs the mutations the Manager requests; it decides no card
// policy itself.
package repo

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Repo is gamecard's persistence implementation. Its methods take the
// transaction the Manager opened; it never opens or commits one itself.
type Repo struct {
	db *gorm.DB
}

// New constructs a Repo bound to db.
func New(db *gorm.DB) *Repo {
	return &Repo{db: db}
}

// GetDB satisfies utils.DBServicer.
func (r *Repo) GetDB() *gorm.DB {
	return r.db
}

// CardGame is a Game not deleted with its card texts and lifecycle facts.
type CardGame struct {
	ID           uint
	UUID         string
	OwnerUUID    string
	Name         string
	Description  string
	CategoryID   *uint
	CategorySlug *string
	Academic     bool
	PublishedAt  *time.Time
}

// FindGame returns gameUUID's Game, locked until tx ends when lock is set,
// or nil when there is no such Game or it was deleted.
func (r *Repo) FindGame(ctx context.Context, tx *gorm.DB, gameUUID string, lock bool) (*CardGame, error) {
	query := `
		SELECT g.id, g.uuid, g.owner_uuid, g.name, g.description, g.category_id,
			(SELECT c.slug FROM game_categories c WHERE c.id = g.category_id) AS category_slug,
			g.academic, g.published_at
		FROM games g WHERE g.uuid = ? AND g.deleted_at IS NULL`
	if lock {
		query += ` FOR UPDATE`
	}
	var found []CardGame
	if err := tx.WithContext(ctx).Raw(query, gameUUID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding game: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// LifecycleFacts is whether a Game has an edition open and a release being
// published.
type LifecycleFacts struct {
	Editing    bool
	Publishing bool
}

// FindLifecycleFacts reads gameID's lifecycle facts.
func (r *Repo) FindLifecycleFacts(ctx context.Context, tx *gorm.DB, gameID uint, editingStatus string) (LifecycleFacts, error) {
	var facts LifecycleFacts
	if err := tx.WithContext(ctx).Raw(`
		SELECT
			EXISTS (SELECT 1 FROM game_editions WHERE game_id = ? AND status = ?) AS editing,
			EXISTS (SELECT 1 FROM game_releases WHERE game_id = ? AND completed_at IS NULL AND abandoned_at IS NULL) AS publishing
	`, gameID, editingStatus, gameID).Scan(&facts).Error; err != nil {
		return LifecycleFacts{}, fmt.Errorf("finding lifecycle facts: %s", err)
	}
	return facts, nil
}

// LiveRelease is a Game's latest completed release with its edition's
// version.
type LiveRelease struct {
	Sequence    int64
	Revision    int64
	VersionUUID string
	CompletedAt time.Time
	// Languages is the JSON list of the languages the game is written in.
	Languages []byte
}

// FindLiveRelease returns gameID's latest completed release, or nil before
// its first publication.
func (r *Repo) FindLiveRelease(ctx context.Context, tx *gorm.DB, gameID uint) (*LiveRelease, error) {
	var found []LiveRelease
	if err := tx.WithContext(ctx).Raw(`
		SELECT r.sequence, r.revision, e.uuid AS version_uuid, r.completed_at, r.languages
		FROM game_releases r
		JOIN game_editions e ON e.id = r.edition_id
		WHERE r.game_id = ? AND r.completed_at IS NOT NULL
		ORDER BY r.sequence DESC
		LIMIT 1
	`, gameID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding live release: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

type historyRow struct {
	ID          uint
	GameID      uint
	Name        *string
	Description *string
	CategoryID  *uint
	Academic    *bool
	CreatedAt   time.Time
}

func (historyRow) TableName() string { return "game_histories" }

// Category is one live entry of the classification vocabulary.
type Category struct {
	ID   uint
	Slug string
}

// FindLiveCategory returns the category slug names while it can still be
// picked, or nil when no live category has that slug.
func (r *Repo) FindLiveCategory(ctx context.Context, tx *gorm.DB, slug string) (*Category, error) {
	var found []Category
	if err := tx.WithContext(ctx).Raw(`
		SELECT id, slug FROM game_categories WHERE slug = ? AND retired_at IS NULL
	`, slug).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding the category: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// UpdateCard writes gameID's card and the history of what changed
// (game_histories keeps only changed fields).
func (r *Repo) UpdateCard(ctx context.Context, tx *gorm.DB, game CardGame, name string, description string, categoryID *uint, academic bool, at time.Time) error {
	if err := tx.WithContext(ctx).Exec(`
		UPDATE games SET name = ?, description = ?, category_id = ?, academic = ?, updated_at = ? WHERE id = ?
	`, name, description, categoryID, academic, at, game.ID).Error; err != nil {
		return fmt.Errorf("updating the card: %s", err)
	}
	history := historyRow{GameID: game.ID, CreatedAt: at}
	if name != game.Name {
		history.Name = &name
	}
	if description != game.Description {
		history.Description = &description
	}
	if !sameCategory(game.CategoryID, categoryID) {
		history.CategoryID = categoryID
	}
	if academic != game.Academic {
		history.Academic = &academic
	}
	if err := tx.WithContext(ctx).Create(&history).Error; err != nil {
		return fmt.Errorf("recording card history: %s", err)
	}
	return nil
}

// Image is one image a card shows.
type Image struct {
	ID        uint
	UUID      string
	Kind      string
	SHA256    string `gorm:"column:sha256"`
	Size      int64
	MIMEType  string `gorm:"column:mime_type"`
	ObjectKey string
	CreatedAt time.Time
}

// FindActiveImages returns the images gameID's card shows, oldest first.
func (r *Repo) FindActiveImages(ctx context.Context, tx *gorm.DB, gameID uint) ([]Image, error) {
	var images []Image
	if err := tx.WithContext(ctx).Raw(`
		SELECT id, uuid, kind, sha256, size, mime_type, object_key, created_at
		FROM game_card_images WHERE game_id = ? AND removed_at IS NULL ORDER BY id
	`, gameID).Scan(&images).Error; err != nil {
		return nil, fmt.Errorf("finding card images: %s", err)
	}
	return images, nil
}

// FindImageByID returns imageID, removed or not, or nil.
func (r *Repo) FindImageByID(ctx context.Context, tx *gorm.DB, imageID uint) (*Image, error) {
	var images []Image
	if err := tx.WithContext(ctx).Raw(`
		SELECT id, uuid, kind, sha256, size, mime_type, object_key, created_at FROM game_card_images WHERE id = ?
	`, imageID).Scan(&images).Error; err != nil {
		return nil, fmt.Errorf("finding card image: %s", err)
	}
	if len(images) == 0 {
		return nil, nil
	}
	return &images[0], nil
}

type imageRow struct {
	ID        uint
	UUID      string
	GameID    uint
	Kind      string
	SHA256    string `gorm:"column:sha256"`
	Size      int64
	MIMEType  string `gorm:"column:mime_type"`
	ObjectKey string
	CreatedAt time.Time
}

func (imageRow) TableName() string { return "game_card_images" }

// CreateImage records an image gameID's card shows and returns its id.
func (r *Repo) CreateImage(ctx context.Context, tx *gorm.DB, gameID uint, image Image) (uint, error) {
	row := imageRow{
		UUID: image.UUID, GameID: gameID, Kind: image.Kind, SHA256: image.SHA256, Size: image.Size,
		MIMEType: image.MIMEType, ObjectKey: image.ObjectKey, CreatedAt: image.CreatedAt,
	}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return 0, fmt.Errorf("recording card image: %s", err)
	}
	return row.ID, nil
}

// RemoveImage writes imageID's removal once; false means it was already
// removed.
func (r *Repo) RemoveImage(ctx context.Context, tx *gorm.DB, imageID uint, at time.Time) (bool, error) {
	result := tx.WithContext(ctx).Exec(`
		UPDATE game_card_images SET removed_at = ? WHERE id = ? AND removed_at IS NULL
	`, at, imageID)
	if result.Error != nil {
		return false, fmt.Errorf("removing card image: %s", result.Error)
	}
	return result.RowsAffected == 1, nil
}

type objectRow struct {
	ID           uint
	SHA256       string `gorm:"column:sha256"`
	Size         int64
	MIMEType     string `gorm:"column:mime_type"`
	ObjectKey    string
	CreatedAt    time.Time
	RegisteredAt time.Time
}

func (objectRow) TableName() string { return "game_card_objects" }

// RegisterObject records card image content about to be stored, once per
// hash; registering it again marks it as being stored now.
func (r *Repo) RegisterObject(ctx context.Context, tx *gorm.DB, sha256 string, size int64, mimeType string, objectKey string, at time.Time) error {
	row := objectRow{SHA256: sha256, Size: size, MIMEType: mimeType, ObjectKey: objectKey, CreatedAt: at, RegisteredAt: at}
	if err := tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return fmt.Errorf("registering card object: %s", err)
	}
	if err := tx.WithContext(ctx).Exec(`
		UPDATE game_card_objects SET registered_at = ?, deleted_at = NULL WHERE sha256 = ?
	`, at, sha256).Error; err != nil {
		return fmt.Errorf("registering card object again: %s", err)
	}
	return nil
}

// ImageRequest is a claimed card image upload request; ImageID is nil until
// the upload that claimed it completes it.
type ImageRequest struct {
	ID      uint
	Kind    string
	SHA256  string `gorm:"column:sha256"`
	ImageID *uint
}

type imageRequestRow struct {
	ID             uint
	GameID         uint
	IdempotencyKey string
	Kind           string
	SHA256         string `gorm:"column:sha256"`
	CreatedAt      time.Time
}

func (imageRequestRow) TableName() string { return "game_card_image_requests" }

// FindImageRequest returns gameID's upload request holding idempotencyKey,
// or nil.
func (r *Repo) FindImageRequest(ctx context.Context, tx *gorm.DB, gameID uint, idempotencyKey string) (*ImageRequest, error) {
	var found []ImageRequest
	if err := tx.WithContext(ctx).Raw(`
		SELECT id, kind, sha256, image_id FROM game_card_image_requests WHERE game_id = ? AND idempotency_key = ?
	`, gameID, idempotencyKey).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding card image request: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// ClaimImageRequest records an upload request and returns its id.
func (r *Repo) ClaimImageRequest(ctx context.Context, tx *gorm.DB, gameID uint, idempotencyKey string, kind string, sha256 string, at time.Time) (uint, error) {
	row := imageRequestRow{GameID: gameID, IdempotencyKey: idempotencyKey, Kind: kind, SHA256: sha256, CreatedAt: at}
	if err := tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return 0, fmt.Errorf("claiming card image request: %s", err)
	}
	if row.ID == 0 {
		return 0, fmt.Errorf("card image request was claimed meanwhile")
	}
	return row.ID, nil
}

// CompleteImageRequest records the image an upload request bound.
func (r *Repo) CompleteImageRequest(ctx context.Context, tx *gorm.DB, requestID uint, imageID uint) error {
	result := tx.WithContext(ctx).Exec(`
		UPDATE game_card_image_requests SET image_id = ? WHERE id = ? AND image_id IS NULL
	`, imageID, requestID)
	if result.Error != nil {
		return fmt.Errorf("completing card image request: %s", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("card image request %d not found or already completed", requestID)
	}
	return nil
}

// OwnedGame is one of a user's Games with its lifecycle facts.
type OwnedGame struct {
	UUID        string
	Name        string
	PublishedAt *time.Time
	Editing     bool
	Publishing  bool
	UpdatedAt   time.Time
}

// ListOwnedGames returns ownerUUID's Games that are not deleted, the most
// recently changed first.
func (r *Repo) ListOwnedGames(ctx context.Context, tx *gorm.DB, ownerUUID string, editingStatus string) ([]OwnedGame, error) {
	var found []OwnedGame
	if err := tx.WithContext(ctx).Raw(`
		SELECT g.uuid, g.name, g.published_at, g.updated_at,
			EXISTS (SELECT 1 FROM game_editions e WHERE e.game_id = g.id AND e.status = ?) AS editing,
			EXISTS (SELECT 1 FROM game_releases r WHERE r.game_id = g.id AND r.completed_at IS NULL AND r.abandoned_at IS NULL) AS publishing
		FROM games g
		WHERE g.owner_uuid = ? AND g.deleted_at IS NULL
		ORDER BY g.updated_at DESC, g.id DESC
	`, editingStatus, ownerUUID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("listing owned games: %s", err)
	}
	return found, nil
}

func sameCategory(current *uint, asked *uint) bool {
	if current == nil || asked == nil {
		return current == asked
	}
	return *current == *asked
}
