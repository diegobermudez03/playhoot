// Package placerequirements is the public read of what one place asks for:
// which functions are offered there, from what declared age, and whether
// the country needs a state or province named. It reads the rules only,
// never a declaration, so it reveals nothing about anybody.
package placerequirements

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/compliance"
	rules "github.com/diegobermudez03/playhoot/compliance/internal/business/marketaccess"
	internalrepo "github.com/diegobermudez03/playhoot/compliance/internal/repo"
	"github.com/diegobermudez03/playhoot/logging"
)

// Service reads place requirements.
type Service struct {
	repo *internalrepo.Repo
	now  func() time.Time
}

// New constructs a Service on db.
func New(db *gorm.DB) *Service { return &Service{repo: internalrepo.New(db), now: time.Now} }

// ReadPlaceRequirements answers what country, and subdivision when given,
// asks for. A place the matrix does not cover answers the default: nothing
// offered, and the default age threshold.
func (s *Service) ReadPlaceRequirements(ctx context.Context, country string, subdivision string) (compliance.PlaceRequirements, error) {
	defer logging.Step(ctx, "compliance.read_place_requirements").Close()

	country = strings.ToUpper(strings.TrimSpace(country))
	subdivision = strings.ToUpper(strings.TrimSpace(subdivision))
	answer := compliance.PlaceRequirements{
		Country: country, Subdivision: subdivision,
		Functions: []compliance.PlaceRequirement{}, ThresholdAge: rules.DefaultThreshold,
	}
	if !rules.ValidCountry(country) || !rules.ValidSubdivision(subdivision) {
		return answer, nil
	}
	db := s.repo.GetDB()
	now := s.now()
	covered, perSubdivision, err := s.repo.CountryCoverage(ctx, db, country, now)
	if err != nil {
		return compliance.PlaceRequirements{}, err
	}
	answer.Covered, answer.SubdivisionRequired = covered, perSubdivision
	// A country whose rules are per state or province says nothing about
	// its functions until one is named: answering the country's own rows
	// would promise what the state may not offer.
	if perSubdivision && subdivision == "" {
		return answer, nil
	}
	found, err := s.repo.PlaceRules(ctx, db, country, subdivision, now)
	if err != nil {
		return compliance.PlaceRequirements{}, err
	}
	inForce := make(map[compliance.Function]internalrepo.MarketRule, len(found))
	for _, rule := range found {
		inForce[compliance.Function(rule.Function)] = rule
	}
	threshold := 0
	for _, function := range compliance.Functions {
		requirement := compliance.PlaceRequirement{Function: function}
		if rule, known := inForce[function]; known {
			// A rule that still notes pending operator conditions does not
			// offer the function, whatever its enabled flag says.
			requirement.Offered = rule.Enabled && strings.TrimSpace(rule.ConditionsNote) == ""
			if rules.AdultFunctions[function] {
				requirement.MinAge = rule.MinAge
				if rule.MinAge > threshold {
					threshold = rule.MinAge
				}
			}
		}
		answer.Functions = append(answer.Functions, requirement)
	}
	if threshold > 0 {
		answer.ThresholdAge = threshold
	}
	logging.LogFields(ctx, logging.Field("place_covered", answer.Covered), logging.Field("place_threshold", answer.ThresholdAge))
	return answer, nil
}
