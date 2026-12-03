// Package ggg is a client for the official Path of Exile (Grinding Gear Games) API.
package ggg

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// GGG response headers.
const (
	HeaderRateLimitAccount      = "X-Rate-Limit-Account"
	HeaderRateLimitAccountState = "X-Rate-Limit-Account-State"
	HeaderRetryAfter            = "Retry-After"
)

const (
	defaultBaseURL        = "https://api.pathofexile.com"
	characterEndpoint     = "/character"
	characterPoe2Endpoint = "/character/poe2"

	requestTimeout = 15 * time.Second
	// defaultRetryAfter is used when a 429 response has no usable Retry-After header.
	defaultRetryAfter = 60 * time.Second
)

// Game identifies which Path of Exile title a character belongs to.
// The two games use different API paths.
const (
	GamePoe1 = "poe1"
	GamePoe2 = "poe2"
)

// rateLimitedUntil stores when each access token may call the API again.
// It is package-level because a new Client is created per request.
var (
	rateLimitedUntil = make(map[string]time.Time)
	rateLimitMutex   sync.RWMutex
)

// RateLimitError is returned when a request is blocked by GGG rate limits.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("rate limited, retry after %v", e.RetryAfter.Round(time.Second))
}

// GamePrefixedName encodes game and name into one Discord select value (e.g. "poe2:MyChar").
func GamePrefixedName(game, name string) string {
	return game + ":" + name
}

// ParseGamePrefixedName decodes GamePrefixedName. A value with no known prefix is PoE1.
func ParseGamePrefixedName(v string) (game, name string) {
	if rest, ok := strings.CutPrefix(v, GamePoe2+":"); ok {
		return GamePoe2, rest
	}
	return GamePoe1, strings.TrimPrefix(v, GamePoe1+":")
}

// Client calls the GGG API for one user's access token.
type Client struct {
	accessToken string
	userAgent   string
	baseURL     string
	httpClient  *http.Client
	// OnResponse is an optional callback that exposes response headers for debugging/probing.
	OnResponse func(headers http.Header)
}

// NewClient creates a client. GGG rejects the default Go User-Agent with 403,
// so userAgent must identify the app: "OAuth {app}/{version} (contact: {address})".
func NewClient(accessToken, userAgent string) *Client {
	return &Client{
		accessToken: accessToken,
		userAgent:   userAgent,
		baseURL:     defaultBaseURL,
		httpClient:  &http.Client{Timeout: requestTimeout},
	}
}

// get sends an authenticated GET and decodes a 200 JSON response into out.
// It returns *RateLimitError without calling the API while the token is in a cooldown.
func (c *Client) get(path string, out any) error {
	rateLimitMutex.RLock()
	until := rateLimitedUntil[c.accessToken]
	rateLimitMutex.RUnlock()

	if time.Now().Before(until) {
		return &RateLimitError{RetryAfter: time.Until(until)}
	}

	req, err := http.NewRequest(http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("User-Agent", c.userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("executing request: %w", err)
	}
	defer resp.Body.Close()

	if c.OnResponse != nil {
		c.OnResponse(resp.Header)
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		retryAfter := defaultRetryAfter
		if secs, err := strconv.Atoi(resp.Header.Get(HeaderRetryAfter)); err == nil && secs > 0 {
			retryAfter = time.Duration(secs) * time.Second
		}

		rateLimitMutex.Lock()
		rateLimitedUntil[c.accessToken] = time.Now().Add(retryAfter)
		rateLimitMutex.Unlock()

		return &RateLimitError{RetryAfter: retryAfter}
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GGG API returned status %d", resp.StatusCode)
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decoding response: %w", err)
	}
	return nil
}

// APICharacter is a character as returned by the character list endpoints.
type APICharacter struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Realm      string `json:"realm"`
	Class      string `json:"class"`
	League     string `json:"league"`
	Level      int    `json:"level"`
	Experience int    `json:"experience"`
	// Game is GamePoe1 or GamePoe2. FetchCharacters sets it; it is not in the JSON.
	Game string `json:"-"`
}

// APIItem is left untyped: the item JSON is large and varies by item kind.
type APIItem any

// APICharacterPassives matches the GGG "passives" object on a character (see developer docs).
type APICharacterPassives struct {
	Hashes              []int            `json:"hashes"`
	HashesEx            []int            `json:"hashes_ex"`
	MasteryEffects      map[string]int   `json:"mastery_effects"`
	Specialisations     map[string][]int `json:"specialisations"`
	SkillOverrides      map[string]any   `json:"skill_overrides"`
	BanditChoice        string           `json:"bandit_choice"`
	PantheonMajor       string           `json:"pantheon_major"`
	PantheonMinor       string           `json:"pantheon_minor"`
	AlternateAscendancy string           `json:"alternate_ascendancy"`
	JewelData           map[string]any   `json:"jewel_data"`
	QuestStats          []string         `json:"quest_stats"`
}

// APICharacterDetailed is the "character" object from GET /character/{name}.
type APICharacterDetailed struct {
	ID         string                `json:"id"`
	Name       string                `json:"name"`
	Realm      string                `json:"realm"`
	Class      string                `json:"class"`
	League     string                `json:"league"`
	Level      int                   `json:"level"`
	Experience int                   `json:"experience"`
	Equipment  []APIItem             `json:"equipment"`
	Inventory  []APIItem             `json:"inventory"`
	Rucksack   []APIItem             `json:"rucksack"`
	Skills     []APIItem             `json:"skills"` // PoE2
	Jewels     []APIItem             `json:"jewels"`
	Passives   *APICharacterPassives `json:"passives"`
}

// FetchCharacters retrieves all characters (PoE1 + PoE2) for the authenticated account.
func (c *Client) FetchCharacters() ([]APICharacter, error) {
	endpoints := []struct {
		path string
		game string
	}{
		{characterEndpoint, GamePoe1},
		{characterPoe2Endpoint, GamePoe2},
	}

	var all []APICharacter
	for _, e := range endpoints {
		var result struct {
			Characters []APICharacter `json:"characters"`
		}
		if err := c.get(e.path, &result); err != nil {
			return nil, fmt.Errorf("%s: %w", e.path, err)
		}
		for i := range result.Characters {
			result.Characters[i].Game = e.game
		}
		all = append(all, result.Characters...)
	}
	return all, nil
}

// FetchCharacter retrieves details for a single character by name.
// game must be GamePoe1 or GamePoe2.
func (c *Client) FetchCharacter(name, game string) (*APICharacterDetailed, error) {
	endpoint := characterEndpoint
	if game == GamePoe2 {
		endpoint = characterPoe2Endpoint
	}

	var envelope struct {
		Character *APICharacterDetailed `json:"character"`
	}
	if err := c.get(endpoint+"/"+url.PathEscape(name), &envelope); err != nil {
		return nil, err
	}
	if envelope.Character == nil {
		return nil, fmt.Errorf(`GGG character response missing "character" object`)
	}
	return envelope.Character, nil
}

// FilterLeagueCharacters drops Standard and Solo Self-Found characters
// and returns at most maxResults of the rest, sorted by level ascending.
func FilterLeagueCharacters(characters []APICharacter, maxResults int) []APICharacter {
	var filtered []APICharacter
	for _, c := range characters {
		if strings.Contains(c.League, "Standard") || strings.Contains(c.League, "Solo") {
			continue
		}
		filtered = append(filtered, c)
	}

	slices.SortFunc(filtered, func(a, b APICharacter) int {
		return a.Level - b.Level
	})

	if len(filtered) > maxResults {
		filtered = filtered[:maxResults]
	}
	return filtered
}
