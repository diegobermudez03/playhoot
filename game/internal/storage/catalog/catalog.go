// Package catalog holds the reads every Discovery answer is built from, so
// the one rule about what may be shown — an approved snapshot of a game its
// owner offers, not withdrawn, not blocked, not deleted — is written once
// and cannot drift between the sections, the search, the sitemap and the
// public card.
package catalog

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game/internal/business/template"
)

// Approved is the status of a combination Discovery may show.
const Approved = "APPROVED"

// offeredGames is the scan every catalog query starts from: the games whose
// offered combination may be shown. It is backed by the partial Discovery
// indexes on games.
const offeredGames = `games g
	JOIN game_publications p ON p.id = g.offered_publication_id
	WHERE g.offered_publication_id IS NOT NULL AND g.discovery_withdrawn_at IS NULL
		AND g.blocked_at IS NULL AND g.deleted_at IS NULL`

// snapshotColumns are the snapshot fields every listed card is built from.
const snapshotColumns = `g.uuid AS game_uuid, p.id AS publication_id, p.card, p.academic,
	p.languages, p.players_min, p.players_max, p.devices, p.grade_support, p.decided_at,
	(SELECT c.slug FROM game_categories c WHERE c.id = p.category_id) AS category_slug,
	g.popularity_score`

// Snapshot is one offered approved combination as the catalog reads it.
type Snapshot struct {
	GameUUID        string
	PublicationID   uint
	Card            []byte
	Academic        bool
	Languages       []byte
	PlayersMin      int
	PlayersMax      int
	Devices         string
	GradeSupport    bool
	DecidedAt       *time.Time
	CategorySlug    *string
	PopularityScore int
	// VersionUUID is the exact version the combination froze, and
	// PermissionTextVersion the permission its owner accepted; only the
	// template read asks for them.
	VersionUUID           string
	PermissionTextVersion *int
	// Featured says the administrative selection currently holds the game.
	Featured bool
}

// Repo reads the catalog.
type Repo struct {
	db *gorm.DB
}

// New constructs a Repo on db.
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// GetDB hands the handle transactions are opened on.
func (r *Repo) GetDB() *gorm.DB { return r.db }

// Filter is one catalog query already resolved to row identifiers: an empty
// field does not filter. TagsAll demands every tag, otherwise any of them.
type Filter struct {
	Text       string
	CategoryID *uint
	TagIDs     []uint
	TagsAll    bool
	Language   string
	// TemplatesOnly keeps only the games currently enabled as templates.
	TemplatesOnly bool
	Limit         int
	Offset        int
}

// Search returns one page of the catalog, most popular first and then most
// recently approved, plus whether another page follows. It reads one row
// more than the page asks for to answer that without a second count.
func (r *Repo) Search(ctx context.Context, filter Filter) ([]Snapshot, bool, error) {
	where, args := filter.conditions()
	args = append(args, filter.Limit+1, filter.Offset)
	var found []Snapshot
	if err := r.db.WithContext(ctx).Raw(`
		SELECT `+snapshotColumns+` FROM `+offeredGames+where+`
		ORDER BY g.popularity_score DESC, p.decided_at DESC NULLS LAST, g.id DESC
		LIMIT ? OFFSET ?
	`, args...).Scan(&found).Error; err != nil {
		return nil, false, fmt.Errorf("searching the catalog: %s", err)
	}
	if len(found) > filter.Limit {
		return found[:filter.Limit], true, nil
	}
	return found, false, nil
}

// conditions builds the filter clause and its bound arguments. Nothing is
// ever interpolated: every value travels as a parameter.
func (f Filter) conditions() (string, []any) {
	where := ""
	args := []any{}
	if f.Text != "" {
		where += ` AND p.card->>'name' ILIKE '%' || ? || '%'`
		args = append(args, f.Text)
	}
	if f.CategoryID != nil {
		where += ` AND p.category_id = ?`
		args = append(args, *f.CategoryID)
	}
	if f.Language != "" {
		where += ` AND p.languages @> to_jsonb(ARRAY[?]::text[])`
		args = append(args, f.Language)
	}
	if len(f.TagIDs) > 0 {
		if f.TagsAll {
			where += ` AND (SELECT COUNT(*) FROM game_publication_tags t
				WHERE t.publication_id = p.id AND t.tag_id IN ?) = ?`
			args = append(args, f.TagIDs, len(f.TagIDs))
		} else {
			where += ` AND EXISTS (SELECT 1 FROM game_publication_tags t
				WHERE t.publication_id = p.id AND t.tag_id IN ?)`
			args = append(args, f.TagIDs)
		}
	}
	if f.TemplatesOnly {
		where += ` AND ` + templateCondition
		args = append(args, string(template.Enable))
	}
	return where, args
}

// templateCondition keeps only the games whose latest template grant
// enabled reuse. It binds the enabling action as a parameter, so every
// caller must append it in the order the clause appears.
const templateCondition = `EXISTS (
	SELECT 1 FROM game_template_grants tg
	WHERE tg.game_id = g.id AND tg.action = ?
		AND tg.id = (SELECT MAX(id) FROM game_template_grants latest WHERE latest.game_id = g.id)
)`

// FindOffered returns the offered approved combination of gameUUID, or nil
// when the game is withdrawn, blocked, deleted, unknown or never approved —
// all of which the public card answers the same way.
func (r *Repo) FindOffered(ctx context.Context, gameUUID string) (*Snapshot, error) {
	var found []Snapshot
	if err := r.db.WithContext(ctx).Raw(`
		SELECT `+snapshotColumns+` FROM `+offeredGames+` AND g.uuid = ?
	`, gameUUID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("reading the public card: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// PublicationTags returns the tag slugs frozen into each of publicationIDs,
// keyed by publication.
func (r *Repo) PublicationTags(ctx context.Context, publicationIDs []uint) (map[uint][]string, error) {
	tags := map[uint][]string{}
	if len(publicationIDs) == 0 {
		return tags, nil
	}
	var rows []struct {
		PublicationID uint
		Slug          string
	}
	if err := r.db.WithContext(ctx).Raw(`
		SELECT t.publication_id, g.slug FROM game_publication_tags t
		JOIN game_tags g ON g.id = t.tag_id
		WHERE t.publication_id IN ?
		ORDER BY g.slug
	`, publicationIDs).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("reading the snapshot tags: %s", err)
	}
	for _, row := range rows {
		tags[row.PublicationID] = append(tags[row.PublicationID], row.Slug)
	}
	return tags, nil
}

// TemplateGames returns which of gameUUIDs are currently offered as
// templates.
func (r *Repo) TemplateGames(ctx context.Context, gameUUIDs []string) (map[string]bool, error) {
	templates := map[string]bool{}
	if len(gameUUIDs) == 0 {
		return templates, nil
	}
	var rows []struct{ UUID string }
	if err := r.db.WithContext(ctx).Raw(`
		SELECT g.uuid FROM games g WHERE g.uuid IN ? AND `+templateCondition,
		gameUUIDs, string(template.Enable)).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("reading the template marks: %s", err)
	}
	for _, row := range rows {
		templates[row.UUID] = true
	}
	return templates, nil
}

// Credit is one template a game was built from.
type Credit struct {
	SourceGameUUID string
	SourceName     string
}

// Credits returns the templates gameUUID was built from, oldest first.
func (r *Repo) Credits(ctx context.Context, gameUUID string) ([]Credit, error) {
	var credits []Credit
	if err := r.db.WithContext(ctx).Raw(`
		SELECT p.source_game_uuid, p.source_name FROM game_provenances p
		JOIN games g ON g.id = p.game_id
		WHERE g.uuid = ? ORDER BY p.id
	`, gameUUID).Scan(&credits).Error; err != nil {
		return nil, fmt.Errorf("reading the credits: %s", err)
	}
	return credits, nil
}

// SessionsStarted counts the Sessions started on gameUUID since a day, from
// game's own usage counters.
func (r *Repo) SessionsStarted(ctx context.Context, gameUUID string, since time.Time) (int, error) {
	var totals []int
	if err := r.db.WithContext(ctx).Raw(`
		SELECT COALESCE(SUM(u.sessions_started), 0) FROM game_usage_days u
		JOIN games g ON g.id = u.game_id
		WHERE g.uuid = ? AND u.day >= ?
	`, gameUUID, since).Scan(&totals).Error; err != nil {
		return 0, fmt.Errorf("reading the usage counters: %s", err)
	}
	if len(totals) == 0 {
		return 0, nil
	}
	return totals[0], nil
}

// SitemapEntry is one public address the dynamic sitemap section lists.
type SitemapEntry struct {
	GameUUID     string
	LastModified time.Time
}

// OfferedAddresses returns one page of the offered games, oldest first so
// pages stay stable while new games are approved.
func (r *Repo) OfferedAddresses(ctx context.Context, limit int, offset int) ([]SitemapEntry, bool, error) {
	var found []SitemapEntry
	if err := r.db.WithContext(ctx).Raw(`
		SELECT g.uuid AS game_uuid, COALESCE(p.decided_at, g.updated_at) AS last_modified
		FROM `+offeredGames+`
		ORDER BY g.id LIMIT ? OFFSET ?
	`, limit+1, offset).Scan(&found).Error; err != nil {
		return nil, false, fmt.Errorf("reading the sitemap addresses: %s", err)
	}
	if len(found) > limit {
		return found[:limit], true, nil
	}
	return found, false, nil
}

// Featured returns the snapshots of the selection an administrator curates,
// in its order: only the games that are still offered and still enabled as
// templates, so a lapsed row simply stops being shown (P05§1).
func (r *Repo) Featured(ctx context.Context, limit int) ([]Snapshot, error) {
	var found []Snapshot
	if err := r.db.WithContext(ctx).Raw(`
		SELECT `+snapshotColumns+`, TRUE AS featured FROM `+offeredGames+` AND `+templateCondition+`
			AND EXISTS (SELECT 1 FROM game_featured_templates f
				WHERE f.game_id = g.id AND f.removed_at IS NULL)
		ORDER BY (SELECT MIN(f.position) FROM game_featured_templates f
			WHERE f.game_id = g.id AND f.removed_at IS NULL), g.id
		LIMIT ?
	`, string(template.Enable), limit).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("reading the featured templates: %s", err)
	}
	return found, nil
}

// LiveFeatured returns which of gameIDs are currently shown as featured
// templates: still offered and still enabled as templates.
func (r *Repo) LiveFeatured(ctx context.Context, gameIDs []uint) (map[uint]bool, error) {
	live := map[uint]bool{}
	if len(gameIDs) == 0 {
		return live, nil
	}
	var rows []struct{ ID uint }
	if err := r.db.WithContext(ctx).Raw(`
		SELECT g.id FROM `+offeredGames+` AND g.id IN ? AND `+templateCondition,
		gameIDs, string(template.Enable)).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("reading the live featured templates: %s", err)
	}
	for _, row := range rows {
		live[row.ID] = true
	}
	return live, nil
}

// CategoryCount is one category and how many templates it holds.
type CategoryCount struct {
	CategoryID uint
	Templates  int
}

// TemplateCategoryCounts counts the offered templates of each category, so
// the template catalog can say where to look without a second query per
// category.
func (r *Repo) TemplateCategoryCounts(ctx context.Context) ([]CategoryCount, error) {
	var counts []CategoryCount
	if err := r.db.WithContext(ctx).Raw(`
		SELECT p.category_id, COUNT(*) AS templates FROM `+offeredGames+`
			AND p.category_id IS NOT NULL AND `+templateCondition+`
		GROUP BY p.category_id
	`, string(template.Enable)).Scan(&counts).Error; err != nil {
		return nil, fmt.Errorf("counting the template categories: %s", err)
	}
	return counts, nil
}

// FindOfferedTemplate returns the offered approved combination of gameUUID
// when its owner currently lets others copy it, or nil. It is the one read
// a copy may start from (P05§3).
func (r *Repo) FindOfferedTemplate(ctx context.Context, gameUUID string) (*Snapshot, error) {
	var found []Snapshot
	if err := r.db.WithContext(ctx).Raw(`
		SELECT `+snapshotColumns+`, p.version_uuid,
			(SELECT tg.permission_text_version FROM game_template_grants tg
				WHERE tg.game_id = g.id ORDER BY tg.id DESC LIMIT 1) AS permission_text_version,
			EXISTS (SELECT 1 FROM game_featured_templates f
				WHERE f.game_id = g.id AND f.removed_at IS NULL) AS featured
		FROM `+offeredGames+` AND g.uuid = ? AND `+templateCondition,
		gameUUID, string(template.Enable)).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("reading the template: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}
