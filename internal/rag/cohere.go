package rag

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	cohereEmbedModel = "embed-english-v3.0"
	cohereEmbedURL   = "https://api.cohere.ai/v1/embed"
	// cohereEmbedBatch is the most texts Cohere accepts in one embed request.
	cohereEmbedBatch = 96
)

// CohereClient calls the Cohere embed endpoint.
type CohereClient struct {
	apiKey     string
	httpClient *http.Client
}

func NewCohereClient(apiKey string) *CohereClient {
	return &CohereClient{
		apiKey:     apiKey,
		httpClient: &http.Client{Timeout: 3 * time.Minute},
	}
}

// Cohere embeds stored text and search queries differently, so the request says which it is.
const (
	inputTypeDocument = "search_document"
	inputTypeQuery    = "search_query"
)

// EmbedDocuments returns one vector per text, in the same order.
func (c *CohereClient) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	all := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += cohereEmbedBatch {
		batch := texts[start:min(start+cohereEmbedBatch, len(texts))]
		embeddings, err := c.embed(ctx, batch, inputTypeDocument)
		if err != nil {
			return nil, err
		}
		all = append(all, embeddings...)
	}
	return all, nil
}

// EmbedQuery returns the vector for one search query.
func (c *CohereClient) EmbedQuery(ctx context.Context, query string) ([]float32, error) {
	embeddings, err := c.embed(ctx, []string{query}, inputTypeQuery)
	if err != nil {
		return nil, err
	}
	return embeddings[0], nil
}

func (c *CohereClient) embed(ctx context.Context, texts []string, inputType string) ([][]float32, error) {
	body, err := json.Marshal(map[string]any{
		"texts":      texts,
		"model":      cohereEmbedModel,
		"input_type": inputType,
	})
	if err != nil {
		return nil, fmt.Errorf("encoding embed request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cohereEmbedURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("calling cohere embed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, fmt.Errorf("cohere embed: status %d: %s", resp.StatusCode, msg)
	}

	var out struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("decoding embed response: %w", err)
	}
	if len(out.Embeddings) != len(texts) {
		return nil, fmt.Errorf("cohere embed: got %d embeddings for %d texts", len(out.Embeddings), len(texts))
	}
	return out.Embeddings, nil
}
