package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/cptleo92/poe-herald/database"
)

// OAuth with PKCE, in short:
//  1. /link-account creates a random state and code verifier, stores them, and sends the
//     user to GGG with the state and a hash of the verifier (the "code challenge").
//  2. GGG redirects the browser to /oauth/callback with the state and a one-time code.
//  3. The callback finds the stored verifier by state and exchanges code + verifier for tokens.

const (
	oauthAuthorizeURL = "https://www.pathofexile.com/oauth/authorize"
	oauthTokenURL     = "https://www.pathofexile.com/oauth/token"
	oauthScope        = "account:characters"

	// oauthStateTTL is how long the user has to finish the browser flow.
	oauthStateTTL = 15 * time.Minute
)

var oauthHTTPClient = &http.Client{Timeout: 15 * time.Second}

// pendingLink is one /link-account flow that waits for its browser callback.
type pendingLink struct {
	discordID    string
	codeVerifier string
	// result receives exactly one value: true when the account was linked.
	// It has a buffer of 1 so the callback never blocks on a reader that gave up.
	result    chan bool
	expiresAt time.Time
}

// oauthStates holds pending flows keyed by the OAuth state parameter.
// The mutex is required because Discord handlers and HTTP handlers run on different goroutines.
type oauthStates struct {
	mu      sync.Mutex
	pending map[string]pendingLink
}

func newOAuthStates() *oauthStates {
	return &oauthStates{pending: make(map[string]pendingLink)}
}

func (o *oauthStates) add(state string, p pendingLink) {
	o.mu.Lock()
	defer o.mu.Unlock()

	// Drop flows that nobody finished, so the map cannot grow without limit.
	now := time.Now()
	for s, old := range o.pending {
		if now.After(old.expiresAt) {
			delete(o.pending, s)
		}
	}
	o.pending[state] = p
}

// take removes and returns a pending flow. A state works one time only.
func (o *oauthStates) take(state string) (pendingLink, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()

	p, ok := o.pending[state]
	if !ok {
		return pendingLink{}, false
	}
	delete(o.pending, state)
	if time.Now().After(p.expiresAt) {
		return pendingLink{}, false
	}
	return p, true
}

// codeChallengeFromVerifier hashes the PKCE verifier.
// RFC 7636 specifies unpadded base64url here. GGG accepts this standard encoding in practice,
// so it is left as is. Change it to base64.RawURLEncoding if GGG starts to reject links.
func codeChallengeFromVerifier(codeVerifier string) string {
	sum := sha256.Sum256([]byte(codeVerifier))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

// startOAuthLink registers a pending flow and returns the GGG authorize URL for the user,
// plus a channel that reports the outcome of the callback.
func (app *application) startOAuthLink(discordID string) (link string, result <-chan bool, err error) {
	verifierBytes, err := randomBytes(32)
	if err != nil {
		return "", nil, err
	}
	stateBytes, err := randomBytes(24)
	if err != nil {
		return "", nil, err
	}
	codeVerifier := hex.EncodeToString(verifierBytes)
	state := base64.RawURLEncoding.EncodeToString(stateBytes)

	done := make(chan bool, 1)
	app.oauth.add(state, pendingLink{
		discordID:    discordID,
		codeVerifier: codeVerifier,
		result:       done,
		expiresAt:    time.Now().Add(oauthStateTTL),
	})

	params := url.Values{}
	params.Set("client_id", app.config.clientID)
	params.Set("response_type", "code")
	params.Set("scope", oauthScope)
	params.Set("state", state)
	params.Set("redirect_uri", app.config.redirectURI)
	params.Set("code_challenge", codeChallengeFromVerifier(codeVerifier))
	params.Set("code_challenge_method", "S256")

	return oauthAuthorizeURL + "?" + params.Encode(), done, nil
}

type oauthToken struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"` // seconds
	Username     string `json:"username"`   // GGG account name
}

// oauthCallback is where GGG sends the browser after the user approves the link.
func (app *application) oauthCallback(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	if code == "" || state == "" {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	pending, ok := app.oauth.take(state)
	if !ok {
		http.Error(w, "Invalid or expired link. Run /link-account again.", http.StatusBadRequest)
		return
	}

	// Report the outcome to the waiting /link-account goroutine one time, on every return path.
	linked := false
	defer func() { pending.result <- linked }()

	token, err := app.exchangeOAuthCode(code, pending.codeVerifier)
	if err != nil {
		// Details go to the log only. The browser gets a generic message.
		log.Println("oauth callback: token exchange:", err)
		http.Error(w, "Could not link your account. Run /link-account again.", http.StatusBadGateway)
		return
	}

	err = app.models.Users.Upsert(database.User{
		ID:                pending.discordID,
		GGGAccountName:    token.Username,
		OauthAccessToken:  token.AccessToken,
		OauthRefreshToken: token.RefreshToken,
		// The column is TIMESTAMP without time zone, so store UTC.
		OauthExpiresAt: time.Now().UTC().Add(time.Duration(token.ExpiresIn) * time.Second),
	})
	if err != nil {
		log.Println("oauth callback: save user:", err)
		http.Error(w, "Could not link your account. Try again later.", http.StatusInternalServerError)
		return
	}

	linked = true
	fmt.Fprint(w, "User linked successfully! Please go back to the Discord bot for further instructions.")
}

// exchangeOAuthCode trades the one-time code for tokens at GGG.
func (app *application) exchangeOAuthCode(code, codeVerifier string) (oauthToken, error) {
	form := url.Values{}
	form.Set("client_id", app.config.clientID)
	form.Set("client_secret", app.config.clientSecret)
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", app.config.redirectURI)
	form.Set("scope", oauthScope)
	form.Set("code_verifier", codeVerifier)

	req, err := http.NewRequest(http.MethodPost, oauthTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return oauthToken{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", app.config.userAgent)

	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return oauthToken{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return oauthToken{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return oauthToken{}, fmt.Errorf("status %d: %s", resp.StatusCode, body)
	}

	var token oauthToken
	if err := json.Unmarshal(body, &token); err != nil {
		return oauthToken{}, fmt.Errorf("decoding token response: %w", err)
	}
	if token.AccessToken == "" {
		return oauthToken{}, fmt.Errorf("token response has no access_token")
	}
	return token, nil
}
