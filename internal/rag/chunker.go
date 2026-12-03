package rag

import "strings"

// A whole wiki page is too large and too broad to embed as one vector: a page on "Bleed"
// may have one paragraph on "Bleed Duration", and a search for that should match the
// paragraph, not the page. So pages are split into chunks, and each chunk is embedded.
//
// Chunks overlap so a sentence cut at a chunk border is still whole in one of the two.
// Sizes are in words as a cheap stand-in for tokens (1 token is about 0.75 words).
const (
	TargetChunkWords = 400
	OverlapWords     = 50
)

// ChunkText splits content into overlapping chunks of about TargetChunkWords words.
// All whitespace, including newlines, collapses to single spaces.
func ChunkText(content string) []string {
	words := strings.Fields(content)

	var chunks []string
	for start := 0; start < len(words); start += TargetChunkWords - OverlapWords {
		end := min(start+TargetChunkWords, len(words))
		chunks = append(chunks, strings.Join(words[start:end], " "))
		if end == len(words) {
			break
		}
	}
	return chunks
}
