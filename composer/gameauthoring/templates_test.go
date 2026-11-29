package gameauthoring

import (
	"github.com/diegobermudez03/playhoot/play/versions"
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/diegobermudez03/playhoot/game"
)

const (
	testTemplateGame    = "6ba7b810-9dad-11d1-80b4-00c04fd430c8"
	testTemplateVersion = "6ba7b811-9dad-11d1-80b4-00c04fd430c8"
)

func TestBrowseAndSearchTemplates(t *testing.T) {
	ctx := context.Background()
	manager, deps := newTestManager(t)
	featured := []game.DiscoveryCard{{GameUUID: testTemplateGame, Name: "Quiz", Template: true}}
	categories := []game.TemplateCategory{{Slug: "trivia", Templates: 1}}
	deps.catalog.EXPECT().FeaturedTemplates(ctx).Return(featured, nil)
	deps.catalog.EXPECT().TemplateCategories(ctx).Return(categories, nil)
	// The template filter is forced on: this search never reaches a game
	// nobody may copy.
	asked := game.DiscoveryQuery{Text: "quiz", Page: 1}
	deps.catalog.EXPECT().SearchDiscovery(ctx, game.DiscoveryQuery{Text: "quiz", Page: 1, TemplatesOnly: true}).
		Return(game.DiscoveryPage{Cards: featured, Page: 1}, nil)

	browse, err := manager.BrowseTemplates(ctx)
	require.NoError(t, err)
	require.Equal(t, TemplateBrowse{Featured: featured, Categories: categories}, browse)
	page, err := manager.SearchTemplates(ctx, asked)
	require.NoError(t, err)
	require.Equal(t, featured, page.Cards)
}

func TestInspectTemplate(t *testing.T) {
	ctx := context.Background()
	found := game.Template{Outcome: game.TemplateFound, GameUUID: testTemplateGame, VersionUUID: testTemplateVersion, Name: "Quiz"}
	brief := `{"format":"playhoot.brief.v1"}`
	code := "export default 1"
	project := `{"format":"playhoot.project.v1","config":{"rounds":{"type":"number"}}}`
	values := `{"format":"playhoot.config.v1","values":{"rounds":5}}`
	snapshot := versions.DraftSnapshot{Revision: 9, Files: []versions.DraftFile{
		{Path: "brief.json", SHA256: "b", Size: int64(len(brief)), Content: &brief},
		{Path: "config.json", SHA256: "c", Size: int64(len(values)), Content: &values},
		{Path: "game.project.json", SHA256: "p", Size: int64(len(project)), Content: &project},
		{Path: "server/game.ts", SHA256: "s", Size: int64(len(code)), Content: &code},
	}}

	t.Run("its_card_brief_manifest_and_files_never_its_code", func(t *testing.T) {
		manager, deps := newTestManager(t)
		deps.templates.EXPECT().FindTemplate(ctx, testTemplateGame).Return(found, nil)
		deps.drafts.EXPECT().ReadDraft(ctx, testTemplateVersion, int64(0), true).Return(snapshot, nil)
		deps.drafts.EXPECT().ReadBuild(ctx, testTemplateVersion, int64(9), gomock.Any()).Return(versions.DraftBuild{Manifest: []byte(`{"players":{"min":1,"max":30}}`)}, nil)

		read, err := manager.InspectTemplate(ctx, testTemplateGame)

		require.NoError(t, err)
		require.True(t, read.Found)
		require.Equal(t, found, read.Template)
		require.Equal(t, int64(9), read.Revision)
		require.Equal(t, brief, *read.Brief)
		require.JSONEq(t, `{"players":{"min":1,"max":30}}`, string(read.Manifest))
		require.JSONEq(t, `{"rounds":{"type":"number"}}`, string(read.ConfigDeclared))
		require.Equal(t, values, *read.ConfigValues)
		for _, file := range read.Files {
			require.Nil(t, file.Content, file.Path)
		}
	})

	t.Run("one_file_of_it_and_the_missing_ones", func(t *testing.T) {
		manager, deps := newTestManager(t)
		deps.templates.EXPECT().FindTemplate(ctx, testTemplateGame).Return(found, nil)
		deps.drafts.EXPECT().ReadDraft(ctx, testTemplateVersion, int64(0), true).Return(snapshot, nil)

		read, err := manager.ReadTemplateFiles(ctx, testTemplateGame, []string{"server/game.ts", "client/x.tsx"})

		require.NoError(t, err)
		require.Len(t, read.Files, 1)
		require.Equal(t, code, *read.Files[0].Content)
		require.Equal(t, []string{"client/x.tsx"}, read.Missing)
	})

	t.Run("a_game_that_is_not_a_template_reads_nothing", func(t *testing.T) {
		manager, deps := newTestManager(t)
		deps.templates.EXPECT().FindTemplate(ctx, testTemplateGame).Return(game.Template{Outcome: game.TemplateNotFound}, nil)

		read, err := manager.InspectTemplate(ctx, testTemplateGame)

		require.NoError(t, err)
		require.False(t, read.Found)
	})
}
