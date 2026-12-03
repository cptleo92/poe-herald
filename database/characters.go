package database

import (
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type CharacterModel struct {
	DB *pgxpool.Pool
}

// Character is a GGG character that a user linked for tracking.
// Game is "poe1" or "poe2" (ggg.GamePoe1 / ggg.GamePoe2) and is never empty.
type Character struct {
	ID         int       `db:"id"`
	UserID     string    `db:"user_id"`
	Name       string    `db:"name"`
	Game       string    `db:"game"`
	Realm      string    `db:"realm"`
	Class      string    `db:"class"`
	League     string    `db:"league"`
	Level      int       `db:"level"`
	Experience int       `db:"experience"`
	GuildID    *string   `db:"guild_id"` // nil when the character was linked in a DM
	LinkedAt   time.Time `db:"linked_at"`
}

const characterColumns = `id, user_id, name, game, realm, class, league, level, experience, guild_id, linked_at`

const insertCharacterQuery = `
	INSERT INTO characters (user_id, name, game, realm, class, league, level, experience, guild_id)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
`

func insertCharacterArgs(c Character) []any {
	return []any{c.UserID, c.Name, c.Game, c.Realm, c.Class, c.League, c.Level, c.Experience, c.GuildID}
}

// Insert links a character. It fails with a duplicate error (see IsDuplicate)
// when the user already linked the same name in the same game.
func (m *CharacterModel) Insert(c Character) error {
	ctx, cancel := queryContext()
	defer cancel()

	_, err := m.DB.Exec(ctx, insertCharacterQuery, insertCharacterArgs(c)...)
	return err
}

// Replace unlinks one character and links another in one transaction,
// so a failed insert does not leave the user with the old character deleted.
// It returns ErrNotFound when the old character is no longer linked.
func (m *CharacterModel) Replace(userID, oldGame, oldName string, replacement Character) error {
	ctx, cancel := queryContext()
	defer cancel()

	tx, err := m.DB.Begin(ctx)
	if err != nil {
		return err
	}
	// Rollback does nothing after a successful Commit.
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `DELETE FROM characters WHERE user_id = $1 AND name = $2 AND game = $3`,
		userID, oldName, oldGame)
	if err != nil {
		return err
	}
	// Without this check, a stale swap menu could add a character past the limit.
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, insertCharacterQuery, insertCharacterArgs(replacement)...); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (m *CharacterModel) ListByGuildID(guildID string) ([]Character, error) {
	return m.list(`SELECT `+characterColumns+` FROM characters WHERE guild_id = $1`, guildID)
}

func (m *CharacterModel) ListByUserID(userID string) ([]Character, error) {
	return m.list(`SELECT `+characterColumns+` FROM characters WHERE user_id = $1 ORDER BY linked_at ASC`, userID)
}

func (m *CharacterModel) list(query string, arg string) ([]Character, error) {
	ctx, cancel := queryContext()
	defer cancel()

	rows, err := m.DB.Query(ctx, query, arg)
	if err != nil {
		return nil, err
	}
	// CollectRows scans every row, closes rows, and returns rows.Err().
	return pgx.CollectRows(rows, pgx.RowToStructByName[Character])
}

// UpdateFromGGG saves the fields that change as the character is played.
func (m *CharacterModel) UpdateFromGGG(c Character) error {
	query := `
		UPDATE characters
		SET realm = $1, class = $2, league = $3, level = $4, experience = $5
		WHERE id = $6
	`

	ctx, cancel := queryContext()
	defer cancel()

	tag, err := m.DB.Exec(ctx, query, c.Realm, c.Class, c.League, c.Level, c.Experience, c.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("update character id=%d: %w", c.ID, ErrNotFound)
	}
	return nil
}

func (m *CharacterModel) Delete(userID, name, game string) error {
	ctx, cancel := queryContext()
	defer cancel()

	_, err := m.DB.Exec(ctx, `DELETE FROM characters WHERE user_id = $1 AND name = $2 AND game = $3`,
		userID, name, game)
	return err
}
