package database

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when a query for a single row matches nothing.
// Callers check it with errors.Is so that "no such row" and "database is down"
// get different handling.
var ErrNotFound = errors.New("database: record not found")

// queryTimeout bounds every query so a stuck database cannot hang a Discord handler.
const queryTimeout = 3 * time.Second

// uniqueViolation is the Postgres error code for a broken UNIQUE or PRIMARY KEY constraint.
const uniqueViolation = "23505"

type Models struct {
	Users        UserModel
	Characters   CharacterModel
	GuildConfigs GuildConfigModel
}

func NewModels(db *pgxpool.Pool) Models {
	return Models{
		Users:        UserModel{DB: db},
		Characters:   CharacterModel{DB: db},
		GuildConfigs: GuildConfigModel{DB: db},
	}
}

// IsDuplicate reports whether err is a unique-constraint violation.
func IsDuplicate(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolation
}

func queryContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), queryTimeout)
}
