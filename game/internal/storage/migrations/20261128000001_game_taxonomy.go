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

// tagRow is a game_tags row as the seed writes it.
type tagRow struct {
	ID        uint `gorm:"primaryKey"`
	Slug      string
	Names     []byte `gorm:"type:jsonb"`
	CreatedAt time.Time
}

func (tagRow) TableName() string { return "game_tags" }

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

// starterTags is the descriptive vocabulary a card picks several of. The
// administrator adds, renames and retires them from then on.
var starterTags = []struct {
	Slug  string
	Names map[string]string
}{
	{"quick", map[string]string{"es": "Partidas cortas", "en": "Quick games", "pt": "Partidas curtas"}},
	{"long-games", map[string]string{"es": "Partidas largas", "en": "Long games", "pt": "Partidas longas"}},
	{"two-players", map[string]string{"es": "Dos jugadores", "en": "Two players", "pt": "Dois jogadores"}},
	{"large-groups", map[string]string{"es": "Grupos grandes", "en": "Large groups", "pt": "Grupos grandes"}},
	{"team-play", map[string]string{"es": "Por equipos", "en": "Team play", "pt": "Em equipas"}},
	{"cooperative", map[string]string{"es": "Cooperativo", "en": "Cooperative", "pt": "Cooperativo"}},
	{"competitive", map[string]string{"es": "Competitivo", "en": "Competitive", "pt": "Competitivo"}},
	{"kids", map[string]string{"es": "Para niños", "en": "For kids", "pt": "Para crianças"}},
	{"teens", map[string]string{"es": "Para adolescentes", "en": "For teens", "pt": "Para adolescentes"}},
	{"adults", map[string]string{"es": "Para adultos", "en": "For adults", "pt": "Para adultos"}},
	{"family", map[string]string{"es": "En familia", "en": "Family", "pt": "Em família"}},
	{"classroom", map[string]string{"es": "Para el aula", "en": "Classroom", "pt": "Para a sala de aula"}},
	{"beginner", map[string]string{"es": "Para empezar", "en": "Beginner", "pt": "Para começar"}},
	{"advanced", map[string]string{"es": "Avanzado", "en": "Advanced", "pt": "Avançado"}},
	{"speed", map[string]string{"es": "Rapidez", "en": "Speed", "pt": "Rapidez"}},
	{"strategy", map[string]string{"es": "Estrategia", "en": "Strategy", "pt": "Estratégia"}},
	{"luck", map[string]string{"es": "Azar", "en": "Luck", "pt": "Sorte"}},
	{"reading", map[string]string{"es": "Lectura", "en": "Reading", "pt": "Leitura"}},
	{"listening", map[string]string{"es": "Escucha", "en": "Listening", "pt": "Escuta"}},
	{"drawing", map[string]string{"es": "Dibujo", "en": "Drawing", "pt": "Desenho"}},
	{"music", map[string]string{"es": "Música", "en": "Music", "pt": "Música"}},
	{"history", map[string]string{"es": "Historia", "en": "History", "pt": "História"}},
	{"geography", map[string]string{"es": "Geografía", "en": "Geography", "pt": "Geografia"}},
	{"vocabulary", map[string]string{"es": "Vocabulario", "en": "Vocabulary", "pt": "Vocabulário"}},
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
			if err := seedCategories(tx); err != nil {
				return err
			}
			return seedTags(tx)
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`DROP TABLE game_taxonomy_changes, game_game_tags, game_tags, game_categories`).Error
		},
	}
}

func seedTags(tx *gorm.DB) error {
	now := time.Now().UTC().Truncate(time.Microsecond)
	for _, tag := range starterTags {
		names, err := json.Marshal(tag.Names)
		if err != nil {
			return fmt.Errorf("encoding the tag names: %s", err)
		}
		row := tagRow{Slug: tag.Slug, Names: names, CreatedAt: now}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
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
