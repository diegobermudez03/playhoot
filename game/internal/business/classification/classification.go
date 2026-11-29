// Package classification holds the pure rules of the vocabularies a card is
// classified with: what a slug and a set of names must look like, and how a
// catalog query is normalized before it is run.
package classification

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/diegobermudez03/playhoot/game"
)

// ErrInvalid is any value that breaks a vocabulary or query rule.
var ErrInvalid = errors.New("invalid classification value")

// slugPattern is the stable key used in public addresses: lowercase words
// joined by single hyphens.
var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

const (
	maxSlugLength = 40
	maxNameLength = 60
	maxPosition   = 999
	maxReason     = 500
)

// NormalizeSlug checks a slug and returns it trimmed and lowercased.
func NormalizeSlug(raw string) (string, error) {
	slug := strings.ToLower(strings.TrimSpace(raw))
	if slug == "" || utf8.RuneCountInString(slug) > maxSlugLength || !slugPattern.MatchString(slug) {
		return "", fmt.Errorf("%w: a slug is lowercase words joined by hyphens, up to %d characters", ErrInvalid, maxSlugLength)
	}
	return slug, nil
}

// NormalizeNames checks that every language is named and returns the names
// trimmed. A language the vocabulary does not use is refused rather than
// silently dropped.
func NormalizeNames(raw map[string]string) (map[string]string, error) {
	names := make(map[string]string, len(game.TaxonomyLanguages))
	for _, language := range game.TaxonomyLanguages {
		name := strings.TrimSpace(raw[language])
		if name == "" || utf8.RuneCountInString(name) > maxNameLength {
			return nil, fmt.Errorf("%w: a name in %s of up to %d characters is required", ErrInvalid, language, maxNameLength)
		}
		names[language] = name
	}
	for language := range raw {
		if !known(language) {
			return nil, fmt.Errorf("%w: %s is not one of the languages entries are named in", ErrInvalid, language)
		}
	}
	return names, nil
}

func known(language string) bool {
	for _, supported := range game.TaxonomyLanguages {
		if language == supported {
			return true
		}
	}
	return false
}

// NormalizePosition checks a category's place in the Discovery order.
func NormalizePosition(position int) (int, error) {
	if position < 1 || position > maxPosition {
		return 0, fmt.Errorf("%w: a position is between 1 and %d", ErrInvalid, maxPosition)
	}
	return position, nil
}

// NormalizeReason checks the reason every administrative change carries.
func NormalizeReason(raw string) (string, error) {
	reason := strings.TrimSpace(raw)
	if reason == "" || utf8.RuneCountInString(reason) > maxReason {
		return "", fmt.Errorf("%w: a reason of up to %d characters is required", ErrInvalid, maxReason)
	}
	return reason, nil
}

// NormalizeQuery bounds a catalog query: the text length, how many tags one
// filter may name, the tag mode and the page. A query asking for more than
// it may is cut to the limit rather than refused, because nothing about it
// is a mistake the person can see.
func NormalizeQuery(query game.DiscoveryQuery) (game.DiscoveryQuery, error) {
	query.Text = strings.TrimSpace(query.Text)
	if length := utf8.RuneCountInString(query.Text); length > 0 && length < game.DiscoveryMinText {
		return query, fmt.Errorf("%w: search text is at least %d characters", ErrInvalid, game.DiscoveryMinText)
	} else if length > game.DiscoveryMaxText {
		return query, fmt.Errorf("%w: search text is at most %d characters", ErrInvalid, game.DiscoveryMaxText)
	}
	if len(query.TagSlugs) > game.DiscoveryMaxTags {
		query.TagSlugs = query.TagSlugs[:game.DiscoveryMaxTags]
	}
	if query.TagMode != game.TagsAll {
		query.TagMode = game.TagsAny
	}
	if query.Page < 1 {
		query.Page = 1
	}
	query.Language = strings.ToLower(strings.TrimSpace(query.Language))
	return query, nil
}
