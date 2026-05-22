package chunk

import "strings"

// Chunk is a slice of a document with its position.
type Chunk struct {
	Index   int
	Content string
}

// Chunker splits documents into overlapping windows.
// Overlap preserves context that would otherwise be cut at a boundary.
type Chunker struct {
	size    int // target words per chunk
	overlap int // words shared between adjacent chunks
}

// New creates a Chunker. size and overlap are measured in words
// (a reasonable proxy for tokens for this purpose).
func New(size, overlap int) *Chunker {
	if size <= 0 {
		size = 500
	}
	if overlap < 0 || overlap >= size {
		overlap = size / 10
	}
	return &Chunker{size: size, overlap: overlap}
}

// Split breaks text into overlapping chunks.
func (c *Chunker) Split(text string) []Chunk {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	if len(words) <= c.size {
		return []Chunk{{Index: 0, Content: strings.Join(words, " ")}}
	}

	var chunks []Chunk
	step := c.size - c.overlap
	idx := 0
	for start := 0; start < len(words); start += step {
		end := start + c.size
		if end > len(words) {
			end = len(words)
		}
		chunks = append(chunks, Chunk{
			Index:   idx,
			Content: strings.Join(words[start:end], " "),
		})
		idx++
		if end == len(words) {
			break
		}
	}
	return chunks
}
