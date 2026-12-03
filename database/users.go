package database

import (
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type UserModel struct {
	DB *pgxpool.Pool
}

// User is a Discord user with a linked GGG account. ID is the Discord user ID.
// The db tags map struct fields to column names for pgx.RowToStructByName.
type User struct {
	ID                string    `db:"id"`
	GGGAccountName    string    `db:"ggg_account_name"`
	OauthAccessToken  string    `db:"oauth_access_token"`
	OauthRefreshToken string    `db:"oauth_refresh_token"`
	OauthExpiresAt    time.Time `db:"oauth_expires_at"`
}

// Upsert stores the user, or replaces the tokens when the user links again.
// When the user links a different GGG account, the characters of the old account are
// unlinked, because the new tokens cannot read them.
func (m *UserModel) Upsert(user User) error {
	query := `
		INSERT INTO users (id, ggg_account_name, oauth_access_token, oauth_refresh_token, oauth_expires_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (id) DO UPDATE SET
			ggg_account_name = EXCLUDED.ggg_account_name,
			oauth_access_token = EXCLUDED.oauth_access_token,
			oauth_refresh_token = EXCLUDED.oauth_refresh_token,
			oauth_expires_at = EXCLUDED.oauth_expires_at
	`

	ctx, cancel := queryContext()
	defer cancel()

	tx, err := m.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
		DELETE FROM characters
		WHERE user_id = $1
		  AND EXISTS (SELECT 1 FROM users WHERE id = $1 AND ggg_account_name <> $2)`,
		user.ID, user.GGGAccountName)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, query,
		user.ID, user.GGGAccountName, user.OauthAccessToken, user.OauthRefreshToken, user.OauthExpiresAt)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Get returns ErrNotFound when the Discord user has no linked account.
func (m *UserModel) Get(id string) (User, error) {
	query := `
		SELECT id, ggg_account_name, oauth_access_token, oauth_refresh_token, oauth_expires_at
		FROM users
		WHERE id = $1
	`

	ctx, cancel := queryContext()
	defer cancel()

	rows, err := m.DB.Query(ctx, query, id)
	if err != nil {
		return User{}, err
	}
	user, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[User])
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return user, err
}
