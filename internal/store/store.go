package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dheerajb/rag-service-go/internal/embed"
	_ "github.com/lib/pq"
)

// ErrNotFound is returned when a document lookup fails.
var ErrNotFound = errors.New("not found")

// Document is an ingested source document.
type Document struct {
	ID        string
	Title     string
	NumChunks int
	CreatedAt time.Time
}

// Match is a retrieved chunk with its similarity score.
type Match struct {
	DocumentID    string
	DocumentTitle string
	ChunkIndex    int
	Content       string
	Score         float64
}

// Store wraps Postgres + pgvector.
type Store struct {
	db *sql.DB
}

func New(dsn string) (*Store, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for {
		if err := db.PingContext(ctx); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("db ping timeout")
		case <-time.After(500 * time.Millisecond):
		}
	}

	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE EXTENSION IF NOT EXISTS vector`,
		`CREATE TABLE IF NOT EXISTS documents (
			id UUID PRIMARY KEY,
			title TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS chunks (
			id BIGSERIAL PRIMARY KEY,
			document_id UUID NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
			chunk_index INT NOT NULL,
			content TEXT NOT NULL,
			embedding vector(%d) NOT NULL
		)`, embed.Dimensions),
		`CREATE INDEX IF NOT EXISTS idx_chunks_doc ON chunks(document_id)`,
		`CREATE INDEX IF NOT EXISTS idx_chunks_embedding ON chunks
			USING ivfflat (embedding vector_cosine_ops) WITH (lists = 100)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("stmt %q: %w", stmt, err)
		}
	}
	return nil
}

// InsertDocument stores a document and its chunk embeddings in one transaction.
func (s *Store) InsertDocument(ctx context.Context, id, title string,
	chunkTexts []string, vectors [][]float32) error {

	if len(chunkTexts) != len(vectors) {
		return fmt.Errorf("chunk/vector count mismatch")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO documents (id, title) VALUES ($1, $2)`, id, title); err != nil {
		return err
	}

	for i, text := range chunkTexts {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO chunks (document_id, chunk_index, content, embedding)
			 VALUES ($1, $2, $3, $4)`,
			id, i, text, vectorLiteral(vectors[i])); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Search returns the top-k chunks most similar to the query vector.
// Uses pgvector's cosine distance operator (<=>).
func (s *Store) Search(ctx context.Context, queryVec []float32, k int) ([]Match, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT c.document_id, d.title, c.chunk_index, c.content,
		        1 - (c.embedding <=> $1) AS score
		 FROM chunks c
		 JOIN documents d ON d.id = c.document_id
		 ORDER BY c.embedding <=> $1
		 LIMIT $2`,
		vectorLiteral(queryVec), k)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var matches []Match
	for rows.Next() {
		var m Match
		if err := rows.Scan(&m.DocumentID, &m.DocumentTitle,
			&m.ChunkIndex, &m.Content, &m.Score); err != nil {
			return nil, err
		}
		matches = append(matches, m)
	}
	return matches, rows.Err()
}

// ListDocuments returns all documents with chunk counts.
func (s *Store) ListDocuments(ctx context.Context) ([]Document, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT d.id, d.title, COUNT(c.id), d.created_at
		 FROM documents d
		 LEFT JOIN chunks c ON c.document_id = d.id
		 GROUP BY d.id
		 ORDER BY d.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var docs []Document
	for rows.Next() {
		var d Document
		if err := rows.Scan(&d.ID, &d.Title, &d.NumChunks, &d.CreatedAt); err != nil {
			return nil, err
		}
		docs = append(docs, d)
	}
	return docs, rows.Err()
}

// DeleteDocument removes a document; chunks cascade.
func (s *Store) DeleteDocument(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM documents WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// vectorLiteral formats a float slice as a pgvector literal: [1,2,3].
func vectorLiteral(v []float32) string {
	parts := make([]string, len(v))
	for i, f := range v {
		parts[i] = fmt.Sprintf("%g", f)
	}
	return "[" + strings.Join(parts, ",") + "]"
}
