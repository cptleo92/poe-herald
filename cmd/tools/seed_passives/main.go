package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"
)

// PassiveNode matches the structure of a single node in GGG's export
type PassiveNode struct {
	Name           string          `json:"name"`
	Stats          []string        `json:"stats"`
	ReminderText   []string        `json:"reminderText"`
	MasteryEffects []MasteryEffect `json:"masteryEffects"`
}

type MasteryEffect struct {
	Effect       int      `json:"effect"`
	Stats        []string `json:"stats"`
	ReminderText []string `json:"reminderText"`
}

// PassiveTree matches the top-level structure of GGG's export
type PassiveTree struct {
	Nodes map[string]PassiveNode `json:"nodes"`
}

// Parses the raw JSON from https://github.com/grindinggear/skilltree-export/blob/master/data.json
// and saves it to the provided database
func main() {
	_ = godotenv.Load() // Ignore error if .env doesn't exist

	if len(os.Args) < 2 {
		fmt.Println("Usage: go run cmd/tools/seed_passives/main.go <path_to_passives_json>")
		os.Exit(1)
	}

	filePath := os.Args[1]
	dbURL := os.Getenv("DB_DSN")
	if dbURL == "" {
		fmt.Println("Error: DB_DSN not found in .env")
		os.Exit(1)
	}

	// 1. Read and Parse JSON
	fmt.Printf("Reading %s...\n", filePath)
	data, err := os.ReadFile(filePath)
	if err != nil {
		fmt.Printf("Error reading file: %v\n", err)
		os.Exit(1)
	}

	var tree PassiveTree
	if err := json.Unmarshal(data, &tree); err != nil {
		fmt.Printf("Error parsing JSON: %v\n", err)
		os.Exit(1)
	}

	// 2. Connect to Database
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		fmt.Printf("Error connecting to database: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	// 3. Queue every insert in one batch (one network round trip), inside one transaction.
	// Postgres aborts a transaction at its first error, so one bad row fails the whole seed.
	fmt.Printf("Parsed %d nodes. Starting seed...\n", len(tree.Nodes))

	query := `
		INSERT INTO passive_nodes (id, name, stats, reminder_text)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO NOTHING
	`

	batch := &pgx.Batch{}
	for hashStr, node := range tree.Nodes {
		// GGG uses string keys for hashes in JSON. Skip "root" and other non-integer keys.
		id, err := strconv.Atoi(hashStr)
		if err != nil {
			continue
		}

		// Mastery parent nodes have no stats of their own, so they get no row.
		if len(node.Stats) > 0 {
			batch.Queue(query, id, node.Name, node.Stats, orEmpty(node.ReminderText))
		}

		// Each mastery effect becomes its own row and shares the parent node's name.
		for _, effect := range node.MasteryEffects {
			batch.Queue(query, effect.Effect, node.Name, effect.Stats, orEmpty(effect.ReminderText))
		}
	}

	tx, err := conn.Begin(ctx)
	if err != nil {
		fmt.Printf("Error starting transaction: %v\n", err)
		os.Exit(1)
	}
	defer tx.Rollback(ctx)

	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		fmt.Printf("Error inserting passives (nothing was saved): %v\n", err)
		os.Exit(1)
	}
	if err := tx.Commit(ctx); err != nil {
		fmt.Printf("Error committing transaction: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Done. Sent %d entries to 'passive_nodes' (existing ids are left as they are).\n", batch.Len())
}

// orEmpty turns a nil slice into an empty one, so the JSONB column stores [] and not null.
func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
