// Package rag stores wiki text as embedded chunks in Postgres (pgvector) and searches them.
package rag

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"
)

// Engine embeds text with Cohere and reads and writes the game_knowledge table.
type Engine struct {
	db     *pgxpool.Pool
	client *CohereClient
}

func NewEngine(db *pgxpool.Pool, client *CohereClient) *Engine {
	return &Engine{db: db, client: client}
}

// Document is one source page to ingest.
type Document struct {
	Title     string
	Category  string
	Game      string // "poe1" or "poe2"
	SourceURL string
	Content   string
}

// IngestDocument chunks and embeds doc, then replaces any chunks stored earlier for the
// same title and game. It returns the number of chunks stored.
func (e *Engine) IngestDocument(ctx context.Context, doc Document) (int, error) {
	chunks := ChunkText(doc.Content)
	if len(chunks) == 0 {
		return 0, fmt.Errorf("no text to ingest")
	}

	embeddings, err := e.client.EmbedDocuments(ctx, chunks)
	if err != nil {
		return 0, fmt.Errorf("embedding chunks: %w", err)
	}

	// One transaction: a page is replaced completely or not at all.
	tx, err := e.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	// Delete by game too. PoE1 and PoE2 both have pages such as "Armour".
	_, err = tx.Exec(ctx, `DELETE FROM game_knowledge WHERE title = $1 AND game = $2`, doc.Title, doc.Game)
	if err != nil {
		return 0, fmt.Errorf("deleting old chunks: %w", err)
	}

	// A batch sends all inserts in one network round trip.
	batch := &pgx.Batch{}
	for i, chunk := range chunks {
		batch.Queue(`
			INSERT INTO game_knowledge (title, category, game, source_url, content, embedding)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			doc.Title, doc.Category, doc.Game, doc.SourceURL, chunk, pgvector.NewVector(embeddings[i]))
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return 0, fmt.Errorf("inserting chunks: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(chunks), nil
}

// SearchResult is one stored chunk that matched a search.
type SearchResult struct {
	Title     string
	Category  string
	Game      string
	SourceURL string
	Content   string
	// Similarity is cosine similarity to the query: 1 is the same direction, 0 is unrelated.
	Similarity float32
}

// Search returns the topK chunks closest in meaning to query.
// game limits the search to "poe1" or "poe2". Empty searches both.
func (e *Engine) Search(ctx context.Context, query string, topK int, game string) ([]SearchResult, error) {
	queryVec, err := e.client.EmbedQuery(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("embedding query: %w", err)
	}

	args := []any{pgvector.NewVector(queryVec), topK}
	where := ""
	if game != "" {
		where = "WHERE game = $3"
		args = append(args, game)
	}

	// "<=>" is the pgvector cosine distance operator. Similarity is 1 minus distance.
	rows, err := e.db.Query(ctx, `
		SELECT title, category, game, COALESCE(source_url, ''), COALESCE(content, ''), 1 - (embedding <=> $1)
		FROM game_knowledge
		`+where+`
		ORDER BY embedding <=> $1
		LIMIT $2`, args...)
	if err != nil {
		return nil, fmt.Errorf("searching: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (SearchResult, error) {
		var r SearchResult
		err := row.Scan(&r.Title, &r.Category, &r.Game, &r.SourceURL, &r.Content, &r.Similarity)
		return r, err
	})
}
