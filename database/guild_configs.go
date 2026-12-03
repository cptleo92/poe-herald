package database

import (
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type GuildConfigModel struct {
	DB *pgxpool.Pool
}

// GuildConfig holds per-server settings. ID is the Discord guild ID.
type GuildConfig struct {
	ID                string `db:"id"`
	ActiveChannelID   string `db:"active_channel_id"`
	ActiveChannelName string `db:"active_channel_name"`
}

func (m *GuildConfigModel) Upsert(gc GuildConfig) error {
	query := `
		INSERT INTO guild_configs (id, active_channel_id, active_channel_name)
		VALUES ($1, $2, $3)
		ON CONFLICT (id) DO UPDATE SET
			active_channel_id = EXCLUDED.active_channel_id,
			active_channel_name = EXCLUDED.active_channel_name
	`

	ctx, cancel := queryContext()
	defer cancel()

	_, err := m.DB.Exec(ctx, query, gc.ID, gc.ActiveChannelID, gc.ActiveChannelName)
	return err
}

// Get returns ErrNotFound when the guild has not run /set-channel.
func (m *GuildConfigModel) Get(id string) (GuildConfig, error) {
	ctx, cancel := queryContext()
	defer cancel()

	rows, err := m.DB.Query(ctx, `SELECT id, active_channel_id, active_channel_name FROM guild_configs WHERE id = $1`, id)
	if err != nil {
		return GuildConfig{}, err
	}
	gc, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[GuildConfig])
	if errors.Is(err, pgx.ErrNoRows) {
		return GuildConfig{}, ErrNotFound
	}
	return gc, err
}

// List returns every configured guild (used by per-guild jobs such as the daily leaderboard).
func (m *GuildConfigModel) List() ([]GuildConfig, error) {
	ctx, cancel := queryContext()
	defer cancel()

	rows, err := m.DB.Query(ctx, `SELECT id, active_channel_id, active_channel_name FROM guild_configs`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[GuildConfig])
}
