package migrations

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// categoryRow is a game_categories row as the seed writes it.
type categoryRow struct {
	ID        uint `gorm:"primaryKey"`
	Slug      string
	Names     []byte `gorm:"type:jsonb"`
	Position  int
	CreatedAt time.Time
}

func (categoryRow) TableName() string { return "game_categories" }

// starterCategories is the classification a game picks one of. The
// administrator renames, reorders and retires them from then on.
var starterCategories = []struct {
	Slug  string
	Names map[string]string
}{
	{"trivia-quizzes", map[string]string{"es": "Trivia y concursos", "en": "Trivia and quizzes", "pt": "Trivia e quizzes"}},
	{"word-games", map[string]string{"es": "Juegos de palabras", "en": "Word games", "pt": "Jogos de palavras"}},
	{"board-cards", map[string]string{"es": "Mesa y cartas", "en": "Board and cards", "pt": "Tabuleiro e cartas"}},
	{"party", map[string]string{"es": "Fiesta", "en": "Party", "pt": "Festa"}},
	{"action-arcade", map[string]string{"es": "Acción y arcade", "en": "Action and arcade", "pt": "Ação e arcade"}},
	{"puzzle-logic", map[string]string{"es": "Rompecabezas y lógica", "en": "Puzzles and logic", "pt": "Quebra-cabeças e lógica"}},
	{"memory", map[string]string{"es": "Memoria", "en": "Memory", "pt": "Memória"}},
	{"math", map[string]string{"es": "Matemáticas", "en": "Maths", "pt": "Matemática"}},
	{"language-learning", map[string]string{"es": "Aprender idiomas", "en": "Language learning", "pt": "Aprender idiomas"}},
	{"science-nature", map[string]string{"es": "Ciencia y naturaleza", "en": "Science and nature", "pt": "Ciência e natureza"}},
}

// migration20261128000001GameTaxonomy adds the administrator-managed
// vocabularies a card is classified with: one category per game and the
// allowed descriptive tags, both retired rather than deleted so existing
// games and snapshots keep their references.
func migration20261128000001GameTaxonomy() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "20261128000001_game_taxonomy",
		Migrate: func(tx *gorm.DB) error {
			statements := []string{
				`CREATE TABLE game_categories (
					id BIGSERIAL PRIMARY KEY,
					slug TEXT NOT NULL UNIQUE,
					names JSONB NOT NULL,
					position INT NOT NULL DEFAULT 0,
					retired_at TIMESTAMPTZ NULL,
					created_by_user_uuid UUID NULL,
					reason TEXT NULL,
					created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
				)`,
				`CREATE TABLE game_tags (
					id BIGSERIAL PRIMARY KEY,
					slug TEXT NOT NULL UNIQUE,
					names JSONB NOT NULL,
					retired_at TIMESTAMPTZ NULL,
					created_by_user_uuid UUID NULL,
					reason TEXT NULL,
					created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
				)`,
				// The working tags of a card: what the next publication
				// request snapshots.
				`CREATE TABLE game_game_tags (
					game_id BIGINT NOT NULL,
					tag_id BIGINT NOT NULL,
					created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
					PRIMARY KEY (game_id, tag_id)
				)`,
				// Every administrative change to a category or a tag.
				`CREATE TABLE game_taxonomy_changes (
					id BIGSERIAL PRIMARY KEY,
					kind TEXT NOT NULL,
					subject_id BIGINT NOT NULL,
					action TEXT NOT NULL,
					detail JSONB NULL,
					created_by_user_uuid UUID NULL,
					reason TEXT NULL,
					created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
				)`,
				`CREATE INDEX game_taxonomy_changes_subject_idx ON game_taxonomy_changes (kind, subject_id)`,
			}
			for _, statement := range statements {
				if err := tx.Exec(statement).Error; err != nil {
					return err
				}
			}
			return seedCategories(tx)
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`DROP TABLE game_taxonomy_changes, game_game_tags, game_tags, game_categories`).Error
		},
	}
}

func seedCategories(tx *gorm.DB) error {
	now := time.Now().UTC().Truncate(time.Microsecond)
	for position, category := range starterCategories {
		names, err := json.Marshal(category.Names)
		if err != nil {
			return fmt.Errorf("encoding the category names: %s", err)
		}
		row := categoryRow{Slug: category.Slug, Names: names, Position: position + 1, CreatedAt: now}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}
