package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/cptleo92/poe-herald/database"
)

func testNewApplication() *application {
	return &application{
		config:       config{env: "development"},
		models:       database.Models{},
		oauth:        newOAuthStates(),
		dbPing:       func(context.Context) error { return nil },
		discordReady: func() bool { return true },
	}
}

func TestHealthcheck(t *testing.T) {
	tests := []struct {
		name         string
		dbErr        error
		discordReady bool
		wantCode     int
		wantStatus   string
		wantFailed   []string
	}{
		{"healthy", nil, true, http.StatusOK, "available", nil},
		{"database down", errors.New("connection refused"), true, http.StatusServiceUnavailable, "unavailable", []string{"database"}},
		{"discord not ready", nil, false, http.StatusServiceUnavailable, "unavailable", []string{"discord"}},
		{"both down", errors.New("connection refused"), false, http.StatusServiceUnavailable, "unavailable", []string{"database", "discord"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := testNewApplication()
			app.dbPing = func(context.Context) error { return tt.dbErr }
			app.discordReady = func() bool { return tt.discordReady }

			req := httptest.NewRequest(http.MethodGet, "/healthcheck", nil)
			rr := httptest.NewRecorder()
			app.healthcheck(rr, req)

			if rr.Code != tt.wantCode {
				t.Errorf("expected status %d; got %d", tt.wantCode, rr.Code)
			}

			var got struct {
				Status      string   `json:"status"`
				Environment string   `json:"environment"`
				Version     string   `json:"version"`
				Failed      []string `json:"failed"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
				t.Fatalf("body is not JSON: %v", err)
			}
			if got.Status != tt.wantStatus {
				t.Errorf("expected status %q; got %q", tt.wantStatus, got.Status)
			}
			// Keep version in every response: deploy.sh matches it, and it shows which build is unhealthy.
			if got.Environment != "development" || got.Version != version {
				t.Errorf("expected environment/version development/%s; got %s/%s", version, got.Environment, got.Version)
			}
			if !slices.Equal(got.Failed, tt.wantFailed) {
				t.Errorf("expected failed %v; got %v", tt.wantFailed, got.Failed)
			}
		})
	}
}

func TestOauthCallback_InvalidParams(t *testing.T) {
	app := testNewApplication()

	tests := []struct {
		name           string
		query          string
		expectedStatus int
		expectedBody   string
	}{
		{"missing params", "", http.StatusBadRequest, "Invalid request"},
		{"missing code", "?state=123", http.StatusBadRequest, "Invalid request"},
		{"missing state", "?code=123", http.StatusBadRequest, "Invalid request"},
		{"unknown state", "?code=123&state=nope", http.StatusBadRequest, "Invalid or expired link"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/oauth/callback"+tt.query, nil)
			rr := httptest.NewRecorder()

			app.oauthCallback(rr, req)

			if rr.Code != tt.expectedStatus {
				t.Errorf("expected status %d; got %d", tt.expectedStatus, rr.Code)
			}
			if body := rr.Body.String(); !strings.Contains(body, tt.expectedBody) {
				t.Errorf("expected body %q; got %q", tt.expectedBody, body)
			}
		})
	}
}
