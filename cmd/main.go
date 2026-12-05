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
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

type application struct {
	config  config
	models  database.Models
	session *discordgo.Session
	oauth   *oauthStates
	// dbPing and discordReady back /healthcheck. They are funcs so tests can fake them.
	dbPing       func(context.Context) error
	discordReady func() bool
}

type config struct {
	port         int
	env          string
	botToken     string
	dbDSN        string
	clientID     string
	clientSecret string
	redirectURI  string
	// userAgent identifies the bot to the GGG API, which rejects the default Go User-Agent.
	userAgent string
	// devGuildID, when set, registers slash commands to that one server only
	// (instant updates, no global clutter). Leave empty in production.
	devGuildID   string
	contactEmail string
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

	requiredEnvVars := []string{"BOT_TOKEN", "DB_DSN", "CLIENT_ID", "CLIENT_SECRET", "REDIRECT_URI", "CONTACT_EMAIL"}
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
	cfg.userAgent = fmt.Sprintf("OAuth poe-herald/1.0.0 (contact: %s)", os.Getenv("CONTACT_EMAIL"))
	cfg.devGuildID = os.Getenv("DEV_GUILD_ID")
	cfg.contactEmail = os.Getenv("CONTACT_EMAIL")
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

	app := &application{
		config: cfg,
		models: database.NewModels(dbpool),
		oauth:  newOAuthStates(),
		dbPing: dbpool.Ping,
	}

	// Activate bot
	log.Println("Creating new Discord session...")
	s, err := openDiscordSession(cfg.botToken)
	if err != nil {
		return fmt.Errorf("creating Discord session: %w", err)
	}

	app.session = s
	app.discordReady = func() bool {
		// discordgo writes DataReady under the session lock, so read it under the lock too.
		s.RLock()
		defer s.RUnlock()
		return s.DataReady
	}

	// Register the handler before Open so no interaction arrives without one.
	s.AddHandler(app.interactionRouter())

	if err := s.Open(); err != nil {
		return fmt.Errorf("connecting to Discord gateway: %w", err)
	}
	defer s.Close()

	// Bulk overwrite is idempotent: it replaces the whole command set in one call, so
	// renamed/removed commands disappear and restarts never leave duplicates.
	// Commands are intentionally NOT deleted on shutdown (that used to wipe prod's
	// commands whenever a local bot sharing the token was stopped).
	commandScope := "global"
	if cfg.devGuildID != "" {
		commandScope = "guild " + cfg.devGuildID
	}
	var cmds []*discordgo.ApplicationCommand
	for _, c := range app.commands() {
		cmds = append(cmds, c.definition)
	}
	if _, err := s.ApplicationCommandBulkOverwrite(s.State.User.ID, cfg.devGuildID, cmds); err != nil {
		return fmt.Errorf("registering commands (%s): %w", commandScope, err)
	}
	log.Printf("Registered %d commands (%s) as bot %q, env=%s, version=%s",
		len(cmds), commandScope, s.State.User.Username, cfg.env, version)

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

	cr, err := app.newCron()
	if err != nil {
		return err
	}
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
