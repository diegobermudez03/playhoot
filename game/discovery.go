package game

import "time"

// Discovery is the public catalog: everything it answers comes from an
// approved publication snapshot of a game its owner currently offers, never
// from the working card.

// Discovery defaults, chosen at implementation time and kept configurable
// where they bound a query.
const (
	// DiscoveryPageSize is how many games one search page answers.
	DiscoveryPageSize = 24
	// DiscoveryPopularSize is how many games the popular section shows.
	DiscoveryPopularSize = 12
	// DiscoveryCategorySample is how many games each category section shows.
	DiscoveryCategorySample = 8
	// DiscoveryMaxTags is how many tags one filter may name.
	DiscoveryMaxTags = 10
	// DiscoveryMinText and DiscoveryMaxText bound the search text.
	DiscoveryMinText = 2
	DiscoveryMaxText = 80
	// DiscoverySitemapPage is how many addresses one sitemap page carries.
	DiscoverySitemapPage = 5000
	// PopularityWindowDays is the window the popularity score counts
	// Sessions started over.
	PopularityWindowDays = 7
	// StatisticsWindowDays is the window the public card's statistics
	// cover, and StatisticsThreshold the number below which no figure is
	// shown at all: real activity or none.
	StatisticsWindowDays = 30
	StatisticsThreshold  = 10
)

// TagMode is how several tags in a filter are combined.
type TagMode string

const (
	// TagsAny matches a game carrying at least one of them.
	TagsAny TagMode = "any"
	// TagsAll matches a game carrying all of them.
	TagsAll TagMode = "all"
)

// DiscoveryQuery is what a catalog search asks for. An empty field does not
// filter; Page counts from 1.
type DiscoveryQuery struct {
	Text          string
	CategorySlug  string
	TagSlugs      []string
	TagMode       TagMode
	Language      string
	TemplatesOnly bool
	Page          int
}

// DiscoveryCard is one game as the catalog lists it: the approved snapshot,
// never the working card. ImageURL fields carry short-lived signed links.
type DiscoveryCard struct {
	GameUUID    string
	Name        string
	Description string
	// LogoURL is a signed link to the snapshot's cover, empty when the
	// snapshot carries none.
	LogoURL      string
	URLExpiresAt time.Time

	CategorySlug string
	TagSlugs     []string
	Academic     bool
	Languages    []string
	PlayersMin   int
	PlayersMax   int
	Devices      string
	GradeSupport bool
	// Template says the owner lets others start a game from this one.
	Template bool
	// ApprovedAt is when the offered combination was approved.
	ApprovedAt time.Time
}

// DiscoveryPage is one page of a search, and whether more follow.
type DiscoveryPage struct {
	Cards []DiscoveryCard
	More  bool
	Page  int
}

// CategorySection is one category of the default view with a sample of its
// games.
type CategorySection struct {
	Slug  string
	Names map[string]string
	Cards []DiscoveryCard
}

// DiscoverySections is the default Discovery view: the popular games and
// the categories with a sample of each.
type DiscoverySections struct {
	Popular    []DiscoveryCard
	Categories []CategorySection
}

// CardStatistics is the real activity of a public card. It is answered only
// at or above StatisticsThreshold; below it nothing is shown.
type CardStatistics struct {
	SessionsStarted int
	WindowDays      int
}

// Credit names one template a game was built from, as the public card shows
// its chain of sources.
type Credit struct {
	SourceGameUUID string
	SourceName     string
}

// PublicCardOutcome is what reading a public card decided.
type PublicCardOutcome string

const (
	// PublicCardFound means the game is offered and the snapshot answered.
	PublicCardFound PublicCardOutcome = "found"
	// PublicCardNotAvailable means the game is withdrawn, blocked, deleted
	// or never approved: Discovery says so and offers the catalog, without
	// telling which of those it is.
	PublicCardNotAvailable PublicCardOutcome = "not_available"
)

// PublicCard is one offered game's approved snapshot as the public page
// reads it, with its photos, real statistics and credits.
type PublicCard struct {
	Outcome PublicCardOutcome
	Card    DiscoveryCard
	// PhotoURLs are signed links to the snapshot's screenshots.
	PhotoURLs []string
	// Statistics is nil below the threshold: no invented activity.
	Statistics *CardStatistics
	Credits    []Credit
}

// SitemapEntry is one public address the host's dynamic sitemap section
// lists, with when the thing behind it last changed.
type SitemapEntry struct {
	GameUUID     string
	CategorySlug string
	LastModified time.Time
}

// SitemapPage is one page of the sitemap feed, and whether more follow.
type SitemapPage struct {
	Entries []SitemapEntry
	More    bool
	Page    int
}

// MyGamesFilter narrows an owner's own list of games. An empty field does
// not filter.
type MyGamesFilter struct {
	Text         string
	CategorySlug string
	TagSlugs     []string
	UpdatedFrom  *time.Time
	UpdatedTo    *time.Time
}

// UsageEvent is one started Session as play reports it, idempotent by Key.
type UsageEvent struct {
	GameUUID  string
	Key       string
	StartedAt time.Time
}

// UsageOutcome is what landing one usage event decided.
type UsageOutcome string

const (
	// UsageRecorded means the day's counter went up.
	UsageRecorded UsageOutcome = "recorded"
	// UsageRepeated means the same event had already been counted.
	UsageRepeated UsageOutcome = "repeated"
	// UsageUnknownGame means no game has that uuid, so nothing was counted.
	UsageUnknownGame UsageOutcome = "unknown_game"
)

// TemplateCategory is one category of the template catalog, with how many
// templates are filed under it right now.
type TemplateCategory struct {
	Slug      string
	Names     map[string]string
	Templates int
}

// MaxFeaturedShown is how many featured templates one browse answers.
const MaxFeaturedShown = MaxFeaturedTemplates
