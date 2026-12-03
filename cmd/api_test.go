package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cptleo92/poe-herald/database"
)

func testNewApplication() *application {
	return &application{
		config: config{env: "development"},
		models: database.Models{},
		oauth:  newOAuthStates(),
	}
}

func TestHealthcheck(t *testing.T) {
	app := testNewApplication()

	req := httptest.NewRequest(http.MethodGet, "/healthcheck", nil)
	rr := httptest.NewRecorder()

	app.healthcheck(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK; got %d", rr.Code)
	}

	var got map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	want := map[string]string{"status": "available", "environment": "development", "version": version}
	if !maps.Equal(got, want) {
		t.Errorf("expected %v; got %v", want, got)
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
