package rag

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Both wikis run MediaWiki. Its API returns "extracts": the plain text of an article,
// so there is no HTML to parse.
const (
	poe1WikiURL = "https://www.poewiki.net"
	poe2WikiURL = "https://www.poe2wiki.net"
)

func wikiBaseURL(game string) string {
	if game == "poe2" {
		return poe2WikiURL
	}
	return poe1WikiURL
}

// WikiPageURL is the public link to a wiki article.
func WikiPageURL(game, title string) string {
	return wikiBaseURL(game) + "/wiki/" + url.PathEscape(title)
}

// WikiClient reads articles and category listings from the PoE1 or PoE2 wiki.
type WikiClient struct {
	game       string
	userAgent  string
	httpClient *http.Client
}

// NewWikiClient creates a client for game ("poe1" or "poe2").
// userAgent should name the app and a contact address, as the wikis ask of bots.
func NewWikiClient(game, userAgent string) *WikiClient {
	return &WikiClient{
		game:      game,
		userAgent: userAgent,
		// Large pages such as "Essence" are slow to extract.
		httpClient: &http.Client{Timeout: 60 * time.Second},
	}
}

// query calls the MediaWiki API with action=query and decodes the JSON response into out.
func (w *WikiClient) query(ctx context.Context, params url.Values, out any) error {
	params.Set("action", "query")
	params.Set("format", "json")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wikiBaseURL(w.game)+"/w/api.php?"+params.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", w.userAgent)

	resp, err := w.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("wiki request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("wiki returned status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decoding wiki response: %w", err)
	}
	return nil
}

// FetchArticle returns the canonical title (after redirects) and plain text of a page.
func (w *WikiClient) FetchArticle(ctx context.Context, pageTitle string) (title, extract string, err error) {
	params := url.Values{}
	params.Set("prop", "extracts")
	params.Set("explaintext", "1")
	params.Set("redirects", "1")
	params.Set("titles", pageTitle)

	// Pages are keyed by page ID, for example {"12345": {...}}.
	var data struct {
		Query struct {
			Pages map[string]struct {
				Title   string `json:"title"`
				Extract string `json:"extract"`
			} `json:"pages"`
		} `json:"query"`
	}
	if err := w.query(ctx, params, &data); err != nil {
		return "", "", err
	}

	// One title was requested, so there is at most one page.
	for _, page := range data.Query.Pages {
		title, extract = page.Title, page.Extract
	}
	if extract == "" {
		return "", "", fmt.Errorf("no text extract for page %q", pageTitle)
	}
	return title, extract, nil
}

// CategoryMembers returns the titles of all article pages in a wiki category.
func (w *WikiClient) CategoryMembers(ctx context.Context, category string) ([]string, error) {
	params := url.Values{}
	params.Set("list", "categorymembers")
	params.Set("cmtitle", "Category:"+category)
	params.Set("cmlimit", "500") // the API maximum per request

	var titles []string
	for {
		var data struct {
			Continue struct {
				CmContinue string `json:"cmcontinue"`
			} `json:"continue"`
			Query struct {
				CategoryMembers []struct {
					Title string `json:"title"`
				} `json:"categorymembers"`
			} `json:"query"`
		}
		if err := w.query(ctx, params, &data); err != nil {
			return nil, err
		}

		for _, member := range data.Query.CategoryMembers {
			// A colon marks a non-article namespace such as "Category:" or "File:".
			if !strings.Contains(member.Title, ":") {
				titles = append(titles, member.Title)
			}
		}

		// Categories with more than 500 pages come in several responses. The API returns
		// a token to pass back for the next one, and omits it on the last.
		if data.Continue.CmContinue == "" {
			return titles, nil
		}
		params.Set("cmcontinue", data.Continue.CmContinue)
	}
}
