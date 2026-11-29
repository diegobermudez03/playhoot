package gamepublication

import (
	"context"
	"errors"
	"fmt"

	"github.com/diegobermudez03/playhoot/compliance"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
)

// templateManager is Game Management's record of whether a game may be
// reused.
type templateManager interface {
	ManageTemplate(ctx context.Context, request game.TemplateGrantRequest) (game.TemplateGrant, error)
}

// permissionTexts is Compliance's published text a creator accepts to let
// others reuse their game.
type permissionTexts interface {
	GetAcceptanceText(ctx context.Context, kind compliance.TextKind, language string, userUUID string) (compliance.AcceptanceText, error)
}

// TemplateOutcome is what EnableTemplate decided.
type TemplateOutcome string

const (
	// TemplateRecorded means the decision is recorded as a new grant.
	TemplateRecorded TemplateOutcome = "recorded"
	// TemplateUnchanged means the game was already in that state.
	TemplateUnchanged TemplateOutcome = "unchanged"
	// TemplateNotFound means the caller owns no game with that uuid.
	TemplateNotFound TemplateOutcome = "not_found"
	// TemplateNotOffered means nothing approved is being offered, so there
	// is no reviewed version for a copy to start from.
	TemplateNotOffered TemplateOutcome = "not_offered"
	// TemplateGameBlocked means an administrative block is in force.
	TemplateGameBlocked TemplateOutcome = "blocked"
	// TemplateAssetsNotConfirmed means the creator did not confirm that
	// every included asset may be reused.
	TemplateAssetsNotConfirmed TemplateOutcome = "assets_not_confirmed"
	// TemplatePermissionUnavailable means no standard permission text is
	// published, so there is nothing to accept.
	TemplatePermissionUnavailable TemplateOutcome = "permission_unavailable"
)

// TemplateDecision is what enabling or disabling reuse decided.
type TemplateDecision struct {
	Outcome TemplateOutcome
	Enabled bool
	// PermissionTextVersion is the version of the standard permission the
	// grant records, set when the game is enabled.
	PermissionTextVersion int
}

// EnableTemplate records that ownerUUID lets others reuse gameUUID, or
// stops new copies. Enabling passes the publishing market gate, records the
// permission text at the exact version served now and needs the asset-rights
// confirmation; disabling asks for none of that.
func (m *Manager) EnableTemplate(ctx context.Context, ownerUUID string, gameUUID string, enable bool, assetsConfirmed bool, language string, approximateCountry string) (TemplateDecision, error) {
	defer logging.Step(ctx, "orchestrator.enable_template").Close()

	request := game.TemplateGrantRequest{
		OwnerUUID: ownerUUID, GameUUID: gameUUID, Enable: enable, AssetsConfirmed: assetsConfirmed,
	}
	if enable {
		if err := m.gate.Require(ctx, ownerUUID, compliance.FunctionPublishGames, approximateCountry); err != nil {
			return TemplateDecision{}, err
		}
		text, err := m.permissions.GetAcceptanceText(ctx, compliance.TextTemplatePermission, language, "")
		if errors.Is(err, compliance.ErrTextNotFound) {
			logging.LogFields(ctx, logging.Field("template_outcome", string(TemplatePermissionUnavailable)))
			return TemplateDecision{Outcome: TemplatePermissionUnavailable}, nil
		}
		if err != nil {
			return TemplateDecision{}, fmt.Errorf("reading the permission text: %s", err)
		}
		request.PermissionTextVersion = text.Version
	}
	granted, err := m.templates.ManageTemplate(ctx, request)
	if err != nil {
		return TemplateDecision{}, fmt.Errorf("recording the template grant: %s", err)
	}
	decision := TemplateDecision{
		Outcome: templateOutcome(granted.Outcome), Enabled: granted.Enabled,
		PermissionTextVersion: granted.PermissionTextVersion,
	}
	logging.LogFields(ctx, logging.Field("template_outcome", string(decision.Outcome)), logging.Field("template_enabled", decision.Enabled))
	return decision, nil
}

// templateOutcome maps Game Management's answer onto the flow's.
func templateOutcome(outcome game.TemplateGrantOutcome) TemplateOutcome {
	switch outcome {
	case game.TemplateGrantRecorded:
		return TemplateRecorded
	case game.TemplateGrantUnchanged:
		return TemplateUnchanged
	case game.TemplateGrantNotOffered:
		return TemplateNotOffered
	case game.TemplateGrantBlocked:
		return TemplateGameBlocked
	case game.TemplateGrantAssetsNotConfirmed:
		return TemplateAssetsNotConfirmed
	default:
		return TemplateNotFound
	}
}
