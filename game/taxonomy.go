package game

import "time"

// The categories and tags a card is classified with are vocabularies the
// administrator manages: entries are retired, never deleted, so existing
// games and approved snapshots keep their references.

// TaxonomyKind says whether an entry is a category or a tag.
type TaxonomyKind string

const (
	// TaxonomyCategory is the one category a game is filed under.
	TaxonomyCategory TaxonomyKind = "category"
	// TaxonomyTag is one of the descriptive tags a game may carry.
	TaxonomyTag TaxonomyKind = "tag"
)

// TaxonomyAction is what an administrative change did to an entry.
type TaxonomyAction string

const (
	// TaxonomyCreate added an entry.
	TaxonomyCreate TaxonomyAction = "create"
	// TaxonomyRename changed its names.
	TaxonomyRename TaxonomyAction = "rename"
	// TaxonomyReorder moved a category in the Discovery order.
	TaxonomyReorder TaxonomyAction = "reorder"
	// TaxonomyRetire took an entry out of the pickers, keeping every
	// reference to it.
	TaxonomyRetire TaxonomyAction = "retire"
)

// TaxonomyEntry is one category or tag with its names in the three
// languages. Position orders the categories in Discovery; a tag has none.
type TaxonomyEntry struct {
	Kind     TaxonomyKind
	Slug     string
	Names    map[string]string
	Position int
	// RetiredAt is set on an entry that can no longer be picked; only the
	// administrative read answers those.
	RetiredAt *time.Time
}

// TaxonomyChange is one administrative change as the admin read shows it.
type TaxonomyChange struct {
	Kind              TaxonomyKind
	Slug              string
	Action            TaxonomyAction
	Detail            map[string]any
	CreatedByUserUUID string
	Reason            string
	CreatedAt         time.Time
}

// Taxonomy is the vocabulary as it is read. Changes is filled only for the
// administrative read.
type Taxonomy struct {
	Categories []TaxonomyEntry
	Tags       []TaxonomyEntry
	Changes    []TaxonomyChange
}

// TaxonomyCommand is one administrative change: Action on the entry Kind
// names Slug. Names is required by create and rename, Position by reorder,
// and Reason by all of them.
type TaxonomyCommand struct {
	AdminUUID string
	Kind      TaxonomyKind
	Action    TaxonomyAction
	Slug      string
	Names     map[string]string
	Position  int
	Reason    string
}

// TaxonomyOutcome is what one administrative change decided.
type TaxonomyOutcome string

const (
	// TaxonomyChanged means the entry was created or changed and the change
	// is recorded.
	TaxonomyChanged TaxonomyOutcome = "changed"
	// TaxonomyUnchanged means the entry already said that.
	TaxonomyUnchanged TaxonomyOutcome = "unchanged"
	// TaxonomyNotFound means no entry of that kind has that slug.
	TaxonomyNotFound TaxonomyOutcome = "not_found"
	// TaxonomyExists means a create was asked for a slug already taken.
	TaxonomyExists TaxonomyOutcome = "exists"
	// TaxonomyInvalid means the command breaks a vocabulary rule: Message
	// says which.
	TaxonomyInvalid TaxonomyOutcome = "invalid"
)

// TaxonomyResult is what changing the vocabulary decided.
type TaxonomyResult struct {
	Outcome TaxonomyOutcome
	Message string
	Entry   *TaxonomyEntry
}

// TaxonomyLanguages are the languages every entry is named in.
var TaxonomyLanguages = []string{"es", "en", "pt"}
