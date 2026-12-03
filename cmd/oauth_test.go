package main

import (
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"testing"
	"time"
)

func TestCodeChallengeFromVerifier(t *testing.T) {
	verifier := "test-verifier-123"
	expectedSum := sha256.Sum256([]byte(verifier))
	expectedChallenge := base64.StdEncoding.EncodeToString(expectedSum[:])

	got := codeChallengeFromVerifier(verifier)
	if got != expectedChallenge {
		t.Errorf("codeChallengeFromVerifier(%q) = %q; want %q", verifier, got, expectedChallenge)
	}
}

func TestCodeChallengeFromVerifier_Deterministic(t *testing.T) {
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	a := codeChallengeFromVerifier(verifier)
	b := codeChallengeFromVerifier(verifier)
	if a != b {
		t.Errorf("code challenge should be deterministic; got %q and %q", a, b)
	}
	if a == "" {
		t.Error("code challenge should not be empty")
	}
}

func TestStartOAuthLink_URLShape(t *testing.T) {
	app := &application{
		config: config{
			clientID:    "poe-herald",
			redirectURI: "https://example.com/callback",
		},
		oauth: newOAuthStates(),
	}
	link, _, err := app.startOAuthLink("test-discord-id")
	if err != nil {
		t.Fatalf("startOAuthLink: %v", err)
	}

	u, err := url.Parse(link)
	if err != nil {
		t.Fatalf("parse URL: %v", err)
	}
	if got := u.Scheme + "://" + u.Host + u.Path; got != oauthAuthorizeURL {
		t.Errorf("URL = %q; want %q", got, oauthAuthorizeURL)
	}

	q := u.Query()
	required := map[string]string{
		"client_id":             "poe-herald",
		"response_type":         "code",
		"scope":                 "account:characters",
		"code_challenge_method": "S256",
		"redirect_uri":          "https://example.com/callback",
	}
	for key, want := range required {
		if got := q.Get(key); got != want {
			t.Errorf("query %q = %q; want %q", key, got, want)
		}
	}
	if q.Get("code_challenge") == "" {
		t.Error("code_challenge must be non-empty")
	}

	// The state in the URL must find the pending flow exactly one time.
	state := q.Get("state")
	pending, ok := app.oauth.take(state)
	if !ok || pending.discordID != "test-discord-id" {
		t.Errorf("take(state) = %+v, %v; want the pending flow for test-discord-id", pending, ok)
	}
	if _, ok := app.oauth.take(state); ok {
		t.Error("a state must not be usable two times")
	}
}

func TestOAuthStates_Expired(t *testing.T) {
	states := newOAuthStates()
	states.add("old", pendingLink{expiresAt: time.Now().Add(-time.Minute)})

	if _, ok := states.take("old"); ok {
		t.Error("an expired state must be rejected")
	}

	// add also removes expired flows that were never taken.
	states.add("old", pendingLink{expiresAt: time.Now().Add(-time.Minute)})
	states.add("new", pendingLink{expiresAt: time.Now().Add(time.Minute)})
	if len(states.pending) != 1 {
		t.Errorf("pending = %d entries; want 1", len(states.pending))
	}
}
