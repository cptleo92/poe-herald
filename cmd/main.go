package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/cptleo92/poe-herald/database"
	"github.com/cptleo92/poe-herald/internal/rag"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

type application struct {
	config    config
	models    database.Models
	session   *discordgo.Session
	ragEngine *rag.Engine
}

type config struct {
	port         int
	env          string
	botToken     string
	dbDSN        string
	clientID     string
	clientSecret string
	redirectURI  string
	// devGuildID, when set, registers slash commands to that one server only
	// (instant updates, no global clutter). Leave empty in production.
	devGuildID string
}

// version is overridden at build time with -ldflags "-X main.version=<git sha>".
var version = "dev"

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
	log.Println("Bot stopped")
}

// run returns errors instead of calling log.Fatal so that deferred cleanup
// (Discord session, DB pool) always runs, even when startup fails.
func run() error {
	// Parse flags
	var cfg config

	flag.IntVar(&cfg.port, "port", 4000, "Port to listen on")
	flag.StringVar(&cfg.env, "env", "development", "Environment (development, production)")
	flag.Parse()

	// Load .env locally. In production systemd injects ~/poe-herald.env (EnvironmentFile in remote/bot.service).
	if cfg.env != "production" {
		if err := godotenv.Load(); err != nil {
			return fmt.Errorf("loading .env file: %w", err)
		}
	}

	requiredEnvVars := []string{"BOT_TOKEN", "DB_DSN", "CLIENT_ID", "CLIENT_SECRET", "REDIRECT_URI"}
	for _, envVar := range requiredEnvVars {
		if os.Getenv(envVar) == "" {
			return fmt.Errorf("missing required environment variable: %s", envVar)
		}
	}

	cfg.botToken = os.Getenv("BOT_TOKEN")
	cfg.dbDSN = os.Getenv("DB_DSN")
	cfg.clientID = os.Getenv("CLIENT_ID")
	cfg.clientSecret = os.Getenv("CLIENT_SECRET")
	cfg.redirectURI = os.Getenv("REDIRECT_URI")
	cfg.devGuildID = os.Getenv("DEV_GUILD_ID")
	if cfg.env == "production" && cfg.devGuildID != "" {
		return errors.New("DEV_GUILD_ID must not be set in production (commands would only appear in one server)")
	}

	// Open postgres connection
	log.Println("Connecting to postgres...")
	dbpool, err := pgxpool.New(context.Background(), cfg.dbDSN)
	if err != nil {
		return fmt.Errorf("connecting to postgres: %w", err)
	}
	defer dbpool.Close()

	var ragEngine *rag.Engine
	if cohereKey := os.Getenv("COHERE_API_KEY"); cohereKey != "" {
		ragEngine = rag.NewEngine(dbpool, rag.NewCohereClient(cohereKey))
		log.Println("RAG engine initialized (/chat enabled)")
	} else {
		log.Println("COHERE_API_KEY not set; /chat disabled")
	}

	app := &application{
		config:    cfg,
		models:    database.NewModels(dbpool),
		ragEngine: ragEngine,
	}

	guildConfigUpsert = app.models.GuildConfigs.UpsertGuildConfig
	characterGetByUserID = app.models.Characters.GetByUserID
	userGet = app.models.Users.GetUser
	oauthLinkGenerate = app.generateOAuthAuthorizationLink
	sendCharSelectMenu = app.sendCharacterSelectMenu
	guildConfigGet = app.models.GuildConfigs.GetByID
	chatCommandStart = app.handleChatCommand
	componentsHandlers["link-character-select"] = app.handleCharacterSelect
	componentsHandlers["remove-character-select"] = app.handleManualRemoveSelect
	componentsHandlers["swap-character-select"] = app.handleSwapLinkCharSelect
	componentsHandlers[chatContextSelectID] = app.handleChatLinkedCharacterSelect
	componentsHandlers[chatPobbButtonID] = app.handleChatPobbButton
	modalHandlers[chatPobbModalID] = app.handleChatPobbModalSubmit

	// Activate bot
	log.Println("Creating new Discord session...")
	s, err := openDiscordSession(cfg.botToken)
	if err != nil {
		return fmt.Errorf("creating Discord session: %w", err)
	}

	if err := s.Open(); err != nil {
		return fmt.Errorf("connecting to Discord gateway: %w", err)
	}
	defer s.Close()

	app.session = s

	// Commands
	s.AddHandler(commandRouter)

	// Bulk overwrite is idempotent: it replaces the whole command set in one call, so
	// renamed/removed commands disappear and restarts never leave duplicates.
	// Commands are intentionally NOT deleted on shutdown (that used to wipe prod's
	// commands whenever a local bot sharing the token was stopped).
	scope := "global"
	if cfg.devGuildID != "" {
		scope = "guild " + cfg.devGuildID
	}
	cmds := make([]*discordgo.ApplicationCommand, 0, len(CommandHandlers))
	for _, v := range CommandHandlers {
		cmds = append(cmds, v.command)
	}
	if _, err := s.ApplicationCommandBulkOverwrite(s.State.User.ID, cfg.devGuildID, cmds); err != nil {
		return fmt.Errorf("registering commands (%s): %w", scope, err)
	}
	log.Printf("Registered %d commands (%s) as bot %q, env=%s, version=%s",
		len(cmds), scope, s.State.User.Username, cfg.env, version)

	log.Println("Bot running...")

	// Start HTTP server
	srv := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.port),
		Handler:      app.routes(),
		IdleTimeout:  time.Minute,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	log.Println("Starting server on port", cfg.port)

	// ListenAndServe always returns http.ErrServerClosed after Shutdown; that is the
	// normal path and must not be treated as a crash.
	serverErr := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	cr := app.initializeCron()
	cr.Start()

	// Wait for interrupt signal or a fatal HTTP server error
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	var runErr error
	select {
	case <-c:
	case runErr = <-serverErr:
		runErr = fmt.Errorf("HTTP server: %w", runErr)
	}

	// Graceful shutdown
	log.Println("Shutting down...")
	cr.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return errors.Join(runErr, fmt.Errorf("shutting down HTTP server: %w", err))
	}

	return runErr
}
