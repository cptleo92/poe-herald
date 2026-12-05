package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/julienschmidt/httprouter"
)

func (app *application) routes() http.Handler {
	router := httprouter.New()
	router.HandlerFunc(http.MethodGet, "/healthcheck", app.healthcheck)
	router.HandlerFunc(http.MethodGet, "/oauth/callback", app.oauthCallback)
	return router
}

// healthcheck reports whether the bot can reach Postgres and Discord. It returns 200
// when both checks pass and 503 with the failed check names when not. The deploy
// script polls it for the version; Better Stack polls it for uptime.
func (app *application) healthcheck(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	failed := []string{}
	if err := app.dbPing(ctx); err != nil {
		log.Println("healthcheck database:", err)
		failed = append(failed, "database")
	}
	if !app.discordReady() {
		failed = append(failed, "discord")
	}

	body := map[string]any{
		"status":      "available",
		"environment": app.config.env,
		"version":     version,
	}
	status := http.StatusOK
	if len(failed) > 0 {
		body["status"] = "unavailable"
		body["failed"] = failed
		status = http.StatusServiceUnavailable
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Println("healthcheck encode:", err)
	}
}
