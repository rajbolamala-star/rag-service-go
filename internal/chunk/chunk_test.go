package chunk

import (
	"strings"
	"testing"
)

func TestSplitShortText(t *testing.T) {
	c := New(500, 50)
	chunks := c.Split("hello world")
	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk, got %d", len(chunks))
	}
}

func TestSplitEmpty(t *testing.T) {
	c := New(500, 50)
	if chunks := c.Split(""); chunks != nil {
		t.Fatalf("expected nil, got %v", chunks)
	}
}

func TestSplitOverlap(t *testing.T) {
	c := New(10, 3)
	words := make([]string, 25)
	for i := range words {
		words[i] = "w"
	}
	text := strings.Join(words, " ")
	chunks := c.Split(text)

	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(chunks))
	}
	// Each chunk (except possibly the last) should have `size` words.
	first := strings.Fields(chunks[0].Content)
	if len(first) != 10 {
		t.Errorf("expected first chunk of 10 words, got %d", len(first))
	}
	// Indexes must be sequential starting at 0.
	for i, ch := range chunks {
		if ch.Index != i {
			t.Errorf("chunk %d has index %d", i, ch.Index)
		}
	}
}
