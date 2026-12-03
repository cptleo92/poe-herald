package rag

import (
	"strings"
	"testing"
)

func TestChunkText(t *testing.T) {
	if got := ChunkText("  \n\t "); got != nil {
		t.Errorf("blank input: got %d chunks; want none", len(got))
	}

	if got := ChunkText("one\ntwo\t three"); len(got) != 1 || got[0] != "one two three" {
		t.Errorf("short input: got %q; want one chunk with single spaces", got)
	}

	// 800 words: chunks start at word 0, 350, 700.
	words := make([]string, 800)
	for i := range words {
		words[i] = "w"
	}
	words[350] = "second"
	words[700] = "third"
	chunks := ChunkText(strings.Join(words, " "))
	if len(chunks) != 3 {
		t.Fatalf("got %d chunks; want 3", len(chunks))
	}
	if !strings.HasPrefix(chunks[1], "second ") || !strings.HasPrefix(chunks[2], "third ") {
		t.Errorf("chunks do not start at the expected overlap offsets")
	}
	if n := len(strings.Fields(chunks[0])); n != TargetChunkWords {
		t.Errorf("first chunk has %d words; want %d", n, TargetChunkWords)
	}
	if n := len(strings.Fields(chunks[2])); n != 100 {
		t.Errorf("last chunk has %d words; want 100", n)
	}
}
