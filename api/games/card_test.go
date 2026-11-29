package games

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	composergameauthoring "github.com/diegobermudez03/playhoot/composer/gameauthoring"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/orchestrator/gameauthoring"
	versionspkg "github.com/diegobermudez03/playhoot/play/versions"
)

func TestHandleReadCard(t *testing.T) {
	expires := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	tests := map[string]func(t *testing.T, deps dependencies) test{
		"the_owner_reads_the_card": func(t *testing.T, deps dependencies) test {
			deps.card.EXPECT().ReadCard(gomock.Any(), callerUUID, gameUUID).Return(game.CardRead{Outcome: game.CardDone, Card: game.Card{
				GameUUID: gameUUID, Name: "Memoria", Editing: true, TagSlugs: []string{"kids", "quick"},
				Logo:   &game.CardImage{UUID: "l-1", MIMEType: "image/png", Size: 3, URL: "https://signed/logo", URLExpiresAt: expires},
				Photos: []game.CardImage{},
			}}, nil)
			return test{method: http.MethodGet, target: "/", gameUUID: gameUUID, noStore: true, expectedCode: http.StatusOK, expectedBody: `{
				"game_uuid":"` + gameUUID + `","name":"Memoria","description":"","tags":["kids","quick"],"academic":false,"published":false,"editing":true,"publishing":false,
				"logo":{"uuid":"l-1","mime_type":"image/png","size":3,"url":"https://signed/logo","url_expires_at":"2026-11-03T10:00:00Z"},"photos":[],"live":null}`}
		},
		"a_published_game_tells_its_live_release": func(t *testing.T, deps dependencies) test {
			deps.card.EXPECT().ReadCard(gomock.Any(), callerUUID, gameUUID).Return(game.CardRead{Outcome: game.CardDone, Card: game.Card{
				GameUUID: gameUUID, Name: "Memoria", Published: true, PublishedAt: &expires, Photos: []game.CardImage{}, TagSlugs: []string{},
				Live: &game.LiveRelease{Sequence: 2, Revision: 7, VersionUUID: "v-7", PublishedAt: expires, Languages: []string{"es", "en"}},
			}}, nil)
			return test{method: http.MethodGet, target: "/", gameUUID: gameUUID, noStore: true, expectedCode: http.StatusOK, expectedBody: `{
				"game_uuid":"` + gameUUID + `","name":"Memoria","description":"","tags":[],"academic":false,"published":true,"published_at":"2026-11-03T10:00:00Z","editing":false,"publishing":false,
				"logo":null,"photos":[],"live":{"release_sequence":2,"revision":7,"version_uuid":"v-7","published_at":"2026-11-03T10:00:00Z","languages":["es","en"]}}`}
		},
		"someone_else": func(t *testing.T, deps dependencies) test {
			deps.card.EXPECT().ReadCard(gomock.Any(), callerUUID, gameUUID).Return(game.CardRead{Outcome: game.CardNotFound}, nil)
			return test{method: http.MethodGet, target: "/", gameUUID: gameUUID, expectedCode: http.StatusNotFound}
		},
	}
	run(t, tests, func(h *Handler) http.HandlerFunc { return h.handleReadCard })
}

func TestHandleUpdateCardAndImages(t *testing.T) {
	name := "Memoria"
	tests := map[string]func(t *testing.T, deps dependencies) test{
		"texts_change": func(t *testing.T, deps dependencies) test {
			deps.card.EXPECT().UpdateCard(gomock.Any(), callerUUID, gameUUID, game.CardChange{Name: &name}).Return(game.CardEdit{Outcome: game.CardDone}, nil)
			return test{method: http.MethodPatch, target: "/", gameUUID: gameUUID, body: `{"name":"Memoria"}`, expectedCode: http.StatusOK, expectedBody: `{"outcome":"done"}`}
		},
		"the_working_tags_are_replaced": func(t *testing.T, deps dependencies) test {
			tags := []string{"kids", "quick"}
			deps.card.EXPECT().UpdateCard(gomock.Any(), callerUUID, gameUUID, game.CardChange{TagSlugs: &tags}).Return(game.CardEdit{Outcome: game.CardDone}, nil)
			return test{method: http.MethodPatch, target: "/", gameUUID: gameUUID, body: `{"tags":["kids","quick"]}`, expectedCode: http.StatusOK, expectedBody: `{"outcome":"done"}`}
		},
		"a_text_too_long": func(t *testing.T, deps dependencies) test {
			deps.card.EXPECT().UpdateCard(gomock.Any(), callerUUID, gameUUID, game.CardChange{Name: &name}).Return(game.CardEdit{Outcome: game.CardInvalid, Message: "too long"}, nil)
			return test{method: http.MethodPatch, target: "/", gameUUID: gameUUID, body: `{"name":"Memoria"}`, expectedCode: http.StatusUnprocessableEntity, expectedBody: `{"code":"invalid_card","message":"too long"}`}
		},
	}
	run(t, tests, func(h *Handler) http.HandlerFunc { return h.handleUpdateCard })

	uploads := map[string]func(t *testing.T, deps dependencies) test{
		"a_logo_is_shown": func(t *testing.T, deps dependencies) test {
			deps.card.EXPECT().UploadImage(gomock.Any(), callerUUID, gameUUID, game.CardLogo, gomock.Any(), "k1").Return(game.CardEdit{Outcome: game.CardDone, Image: &game.CardImage{UUID: "l-1", MIMEType: "image/png", Size: 3}}, nil)
			return test{method: http.MethodPut, target: "/", gameUUID: gameUUID, body: "png", headers: map[string]string{"Idempotency-Key": "k1"}, expectedCode: http.StatusOK, expectedBody: `{"outcome":"done","image":{"uuid":"l-1","mime_type":"image/png","size":3}}`}
		},
		"too_large": func(t *testing.T, deps dependencies) test {
			deps.card.EXPECT().UploadImage(gomock.Any(), callerUUID, gameUUID, game.CardLogo, gomock.Any(), "k1").Return(game.CardEdit{Outcome: game.CardImageTooLarge, Message: "big"}, nil)
			return test{method: http.MethodPut, target: "/", gameUUID: gameUUID, body: "png", headers: map[string]string{"Idempotency-Key": "k1"}, expectedCode: http.StatusRequestEntityTooLarge}
		},
		"a_reused_key": func(t *testing.T, deps dependencies) test {
			deps.card.EXPECT().UploadImage(gomock.Any(), callerUUID, gameUUID, game.CardLogo, gomock.Any(), "k1").Return(game.CardEdit{}, game.ErrIdempotencyConflict)
			return test{method: http.MethodPut, target: "/", gameUUID: gameUUID, body: "png", headers: map[string]string{"Idempotency-Key": "k1"}, expectedCode: http.StatusConflict}
		},
		"no_key": func(t *testing.T, deps dependencies) test {
			return test{method: http.MethodPut, target: "/", gameUUID: gameUUID, body: "png", expectedCode: http.StatusBadRequest}
		},
	}
	run(t, uploads, func(h *Handler) http.HandlerFunc { return h.handleUploadLogo })
}

func TestHandleFinishVersion(t *testing.T) {
	release := &game.Release{UUID: "r-1", Sequence: 1, VersionUUID: "v-1", Revision: 3}
	post := func(body string) test {
		return test{method: http.MethodPost, target: "/", gameUUID: gameUUID, body: body, noStore: true}
	}
	tests := map[string]func(t *testing.T, deps dependencies) test{
		"finished_and_chosen_by_default": func(t *testing.T, deps dependencies) test {
			deps.pub.EXPECT().FinishVersion(gomock.Any(), callerUUID, gameUUID, gomock.Nil(), true, "k1").Return(gameauthoring.FinishedVersion{Outcome: gameauthoring.VersionFinished, Release: release, ChosenForNewSessions: true}, nil)
			tc := post(`{"idempotency_key":"k1"}`)
			tc.expectedCode = http.StatusOK
			tc.expectedBody = `{"outcome":"finished","release_uuid":"r-1","sequence":1,"version_uuid":"v-1","revision":3,"chosen_for_new_sessions":true}`
			return tc
		},
		"finished_without_using_it_for_new_sessions": func(t *testing.T, deps dependencies) test {
			deps.pub.EXPECT().FinishVersion(gomock.Any(), callerUUID, gameUUID, gomock.Nil(), false, "k1").Return(gameauthoring.FinishedVersion{Outcome: gameauthoring.VersionFinished, Release: release}, nil)
			tc := post(`{"use_for_new_sessions":false,"idempotency_key":"k1"}`)
			tc.expectedCode = http.StatusOK
			tc.expectedBody = `{"outcome":"finished","release_uuid":"r-1","sequence":1,"version_uuid":"v-1","revision":3,"chosen_for_new_sessions":false}`
			return tc
		},
		"not_ready": func(t *testing.T, deps dependencies) test {
			deps.pub.EXPECT().FinishVersion(gomock.Any(), callerUUID, gameUUID, gomock.Nil(), true, "k1").Return(gameauthoring.FinishedVersion{Outcome: gameauthoring.FinishNotReady, Blockers: []gameauthoring.PublishBlocker{
				{Code: "name_required"}, {Code: "missing_required_assets", Keys: []string{"cardBack"}},
			}}, nil)
			tc := post(`{"idempotency_key":"k1"}`)
			tc.expectedCode = http.StatusConflict
			tc.expectedBody = `{"code":"not_ready","message":"the version is not ready to be finished","blockers":[{"code":"name_required"},{"code":"missing_required_assets","keys":["cardBack"]}]}`
			return tc
		},
		"not_editable": func(t *testing.T, deps dependencies) test {
			deps.pub.EXPECT().FinishVersion(gomock.Any(), callerUUID, gameUUID, gomock.Nil(), true, "k1").Return(gameauthoring.FinishedVersion{Outcome: gameauthoring.FinishNotEditable}, nil)
			tc := post(`{"idempotency_key":"k1"}`)
			tc.expectedCode = http.StatusConflict
			return tc
		},
		"finished_with_a_name": func(t *testing.T, deps dependencies) test {
			name := "Memoria"
			deps.pub.EXPECT().FinishVersion(gomock.Any(), callerUUID, gameUUID, &name, true, "k1").Return(gameauthoring.FinishedVersion{Outcome: gameauthoring.VersionFinished, Release: release, ChosenForNewSessions: true}, nil)
			tc := post(`{"name":"Memoria","idempotency_key":"k1"}`)
			tc.expectedCode = http.StatusOK
			return tc
		},
		"no_key": func(t *testing.T, deps dependencies) test {
			tc := post(`{}`)
			tc.expectedCode = http.StatusBadRequest
			return tc
		},
		"failure": func(t *testing.T, deps dependencies) test {
			deps.pub.EXPECT().FinishVersion(gomock.Any(), callerUUID, gameUUID, gomock.Nil(), true, "k1").Return(gameauthoring.FinishedVersion{}, errors.New("down"))
			tc := post(`{"idempotency_key":"k1"}`)
			tc.expectedCode = http.StatusInternalServerError
			return tc
		},
	}
	run(t, tests, func(h *Handler) http.HandlerFunc { return h.handleFinishVersion })
}

func TestHandleChooseVersion(t *testing.T) {
	const versionUUID = "16fd2706-8baf-433b-82eb-8c7fada847da"
	put := func(body string) test {
		return test{method: http.MethodPut, target: "/", gameUUID: gameUUID, body: body, noStore: true}
	}
	tests := map[string]func(t *testing.T, deps dependencies) test{
		"chooses_a_previous_version": func(t *testing.T, deps dependencies) test {
			deps.pub.EXPECT().SwitchCurrentVersion(gomock.Any(), callerUUID, gameUUID, versionUUID).Return(gameauthoring.VersionSwitch{Outcome: gameauthoring.VersionSwitched, ChosenVersionUUID: versionUUID}, nil)
			tc := put(`{"version_uuid":"` + versionUUID + `"}`)
			tc.expectedCode = http.StatusOK
			tc.expectedBody = `{"chosen_version_uuid":"` + versionUUID + `"}`
			return tc
		},
		"an_empty_body_makes_the_game_unavailable": func(t *testing.T, deps dependencies) test {
			deps.pub.EXPECT().SwitchCurrentVersion(gomock.Any(), callerUUID, gameUUID, "").Return(gameauthoring.VersionSwitch{Outcome: gameauthoring.VersionSwitched}, nil)
			tc := put(`{}`)
			tc.expectedCode = http.StatusOK
			tc.expectedBody = `{"chosen_version_uuid":""}`
			return tc
		},
		"a_version_still_being_edited": func(t *testing.T, deps dependencies) test {
			deps.pub.EXPECT().SwitchCurrentVersion(gomock.Any(), callerUUID, gameUUID, versionUUID).Return(gameauthoring.VersionSwitch{Outcome: gameauthoring.SwitchVersionNotReady}, nil)
			tc := put(`{"version_uuid":"` + versionUUID + `"}`)
			tc.expectedCode = http.StatusConflict
			return tc
		},
		"another_persons_game": func(t *testing.T, deps dependencies) test {
			deps.pub.EXPECT().SwitchCurrentVersion(gomock.Any(), callerUUID, gameUUID, versionUUID).Return(gameauthoring.VersionSwitch{Outcome: gameauthoring.SwitchNotFound}, nil)
			tc := put(`{"version_uuid":"` + versionUUID + `"}`)
			tc.expectedCode = http.StatusNotFound
			return tc
		},
	}
	run(t, tests, func(h *Handler) http.HandlerFunc { return h.handleChooseVersion })
}

func TestHandleListGameVersions(t *testing.T) {
	createdAt := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	finishedAt := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	tests := map[string]func(t *testing.T, deps dependencies) test{
		"the_owner_reads_the_history": func(t *testing.T, deps dependencies) test {
			deps.versions.EXPECT().ListGameVersions(gomock.Any(), callerUUID, gameUUID).Return(composergameauthoring.GameVersionsReadResult{
				Outcome: composergameauthoring.GameVersionsRead,
				Versions: []composergameauthoring.GameVersion{
					{Version: versionspkg.Version{UUID: "v-2", Status: versionspkg.VersionDraft, Revision: 4, CreatedAt: createdAt}},
					{Version: versionspkg.Version{UUID: "v-1", Status: versionspkg.VersionExecutable, Revision: 3, Languages: []string{"es"}, CreatedAt: createdAt, ExecutableAt: finishedAt}, ChosenForNewSessions: true},
				},
				ChosenVersionUUID: "v-1",
			}, nil)
			return test{method: http.MethodGet, target: "/", gameUUID: gameUUID, noStore: true, expectedCode: http.StatusOK, expectedBody: `{
				"versions":[
					{"version_uuid":"v-2","status":"draft","revision":4,"created_at":"2026-11-03T10:00:00Z","chosen_for_new_sessions":false},
					{"version_uuid":"v-1","status":"executable","revision":3,"languages":["es"],"created_at":"2026-11-03T10:00:00Z","finished_at":"2026-11-04T10:00:00Z","chosen_for_new_sessions":true}
				],"chosen_version_uuid":"v-1"}`}
		},
		"another_persons_game": func(t *testing.T, deps dependencies) test {
			deps.versions.EXPECT().ListGameVersions(gomock.Any(), callerUUID, gameUUID).Return(composergameauthoring.GameVersionsReadResult{Outcome: composergameauthoring.GameVersionsNotFound}, nil)
			return test{method: http.MethodGet, target: "/", gameUUID: gameUUID, expectedCode: http.StatusNotFound}
		},
	}
	run(t, tests, func(h *Handler) http.HandlerFunc { return h.handleListGameVersions })
}

func TestHandleOpenEdition(t *testing.T) {
	tests := map[string]func(t *testing.T, deps dependencies) test{
		"opened": func(t *testing.T, deps dependencies) test {
			deps.pub.EXPECT().OpenEdition(gomock.Any(), callerUUID, gameUUID, "k1").Return(gameauthoring.EditionOpening{Outcome: game.EditionOpened, VersionUUID: "v-2", Revision: 1}, nil)
			return test{method: http.MethodPost, target: "/", gameUUID: gameUUID, body: `{"idempotency_key":"k1"}`, expectedCode: http.StatusCreated, expectedBody: `{"version_uuid":"v-2","revision":1}`}
		},
		"never_published": func(t *testing.T, deps dependencies) test {
			deps.pub.EXPECT().OpenEdition(gomock.Any(), callerUUID, gameUUID, "k1").Return(gameauthoring.EditionOpening{Outcome: game.EditionNotPublished}, nil)
			return test{method: http.MethodPost, target: "/", gameUUID: gameUUID, body: `{"idempotency_key":"k1"}`, expectedCode: http.StatusConflict, expectedBody: `{"code":"not_published","message":"the game was never published: keep editing its first edition"}`}
		},
	}
	run(t, tests, func(h *Handler) http.HandlerFunc { return h.handleOpenEdition })
}
