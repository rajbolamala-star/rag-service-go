package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/dheerajb/rag-service-go/internal/chunk"
	"github.com/dheerajb/rag-service-go/internal/embed"
	"github.com/dheerajb/rag-service-go/internal/llm"
	"github.com/dheerajb/rag-service-go/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	ingestTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "rag_ingest_total", Help: "Document ingestion requests",
	}, []string{"status"})

	queryTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "rag_query_total", Help: "Query requests",
	}, []string{"status"})

	queryLatency = promauto.NewHistogram(prometheus.HistogramOpts{
		Name: "rag_query_duration_seconds", Help: "End-to-end query latency",
	})
)

// Config holds tunables for the RAG pipeline.
type Config struct {
	TopK         int
	ChunkSize    int
	ChunkOverlap int
}

// Handler wires together the store, embedder, LLM, and chunker.
type Handler struct {
	store    *store.Store
	embedder embed.Embedder
	model    llm.LLM
	chunker  *chunk.Chunker
	cfg      Config
}

func NewHandler(s *store.Store, e embed.Embedder, m llm.LLM, cfg Config) *Handler {
	return &Handler{
		store:    s,
		embedder: e,
		model:    m,
		chunker:  chunk.New(cfg.ChunkSize, cfg.ChunkOverlap),
		cfg:      cfg,
	}
}

// --- Ingest ---

type ingestRequest struct {
	Title   string `json:"title" binding:"required"`
	Content string `json:"content" binding:"required"`
}

type ingestResponse struct {
	DocumentID string `json:"document_id"`
	NumChunks  int    `json:"num_chunks"`
}

func (h *Handler) IngestDocument(c *gin.Context) {
	var req ingestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ingestTotal.WithLabelValues("bad_request").Inc()
		c.JSON(http.StatusBadRequest, gin.H{"error": "title and content required"})
		return
	}

	chunks := h.chunker.Split(req.Content)
	if len(chunks) == 0 {
		ingestTotal.WithLabelValues("empty").Inc()
		c.JSON(http.StatusBadRequest, gin.H{"error": "content produced no chunks"})
		return
	}

	texts := make([]string, len(chunks))
	for i, ch := range chunks {
		texts[i] = ch.Content
	}

	vectors, err := h.embedder.Embed(c.Request.Context(), texts)
	if err != nil {
		ingestTotal.WithLabelValues("embed_error").Inc()
		c.JSON(http.StatusBadGateway, gin.H{"error": "embedding failed: " + err.Error()})
		return
	}

	docID := uuid.New().String()
	if err := h.store.InsertDocument(c.Request.Context(), docID, req.Title, texts, vectors); err != nil {
		ingestTotal.WithLabelValues("store_error").Inc()
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	ingestTotal.WithLabelValues("success").Inc()
	c.JSON(http.StatusCreated, ingestResponse{DocumentID: docID, NumChunks: len(chunks)})
}

// --- Query ---

type queryRequest struct {
	Question string `json:"question" binding:"required"`
}

type sourceCitation struct {
	DocumentID    string  `json:"document_id"`
	DocumentTitle string  `json:"document_title"`
	ChunkIndex    int     `json:"chunk_index"`
	Score         float64 `json:"score"`
}

type queryResponse struct {
	Answer  string           `json:"answer"`
	Sources []sourceCitation `json:"sources"`
	Model   string           `json:"model"`
}

func (h *Handler) Query(c *gin.Context) {
	timer := prometheus.NewTimer(queryLatency)
	defer timer.ObserveDuration()

	var req queryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		queryTotal.WithLabelValues("bad_request").Inc()
		c.JSON(http.StatusBadRequest, gin.H{"error": "question required"})
		return
	}

	// 1. Embed the question.
	qVecs, err := h.embedder.Embed(c.Request.Context(), []string{req.Question})
	if err != nil || len(qVecs) == 0 {
		queryTotal.WithLabelValues("embed_error").Inc()
		c.JSON(http.StatusBadGateway, gin.H{"error": "embedding failed"})
		return
	}

	// 2. Retrieve top-k chunks.
	matches, err := h.store.Search(c.Request.Context(), qVecs[0], h.cfg.TopK)
	if err != nil {
		queryTotal.WithLabelValues("search_error").Inc()
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if len(matches) == 0 {
		queryTotal.WithLabelValues("no_context").Inc()
		c.JSON(http.StatusOK, queryResponse{
			Answer:  "No relevant documents found. Try ingesting documents first.",
			Sources: []sourceCitation{},
			Model:   h.model.Name(),
		})
		return
	}

	// 3. Augment the prompt with retrieved context.
	system, user := buildPrompt(req.Question, matches)

	// 4. Generate. On LLM failure, degrade gracefully — return the
	//    retrieved chunks so the user still gets something useful.
	answer, err := h.model.Complete(c.Request.Context(), system, user)
	if err != nil {
		queryTotal.WithLabelValues("llm_degraded").Inc()
		c.JSON(http.StatusOK, queryResponse{
			Answer:  "LLM unavailable. Most relevant retrieved context:\n\n" + topContext(matches),
			Sources: toCitations(matches),
			Model:   "degraded",
		})
		return
	}

	queryTotal.WithLabelValues("success").Inc()
	c.JSON(http.StatusOK, queryResponse{
		Answer:  answer,
		Sources: toCitations(matches),
		Model:   h.model.Name(),
	})
}

// --- Documents ---

func (h *Handler) ListDocuments(c *gin.Context) {
	docs, err := h.store.ListDocuments(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"documents": docs})
}

func (h *Handler) DeleteDocument(c *gin.Context) {
	id := c.Param("id")
	if err := h.store.DeleteDocument(c.Request.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "document not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

func (h *Handler) Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":   "ok",
		"embedder": h.embedder.Name(),
		"llm":      h.model.Name(),
	})
}

// --- Helpers ---

// buildPrompt assembles a grounded system+user prompt from retrieved chunks.
func buildPrompt(question string, matches []store.Match) (system, user string) {
	system = "You are a helpful assistant. Answer the question using ONLY the " +
		"provided context. If the context does not contain the answer, say so. " +
		"Cite sources by their [Source N] label."

	var sb strings.Builder
	sb.WriteString("Context:\n")
	for i, m := range matches {
		sb.WriteString(fmt.Sprintf("[Source %d - %s]\n%s\n\n",
			i+1, m.DocumentTitle, m.Content))
	}
	sb.WriteString("Question: " + question + "\n")
	sb.WriteString("Answer:")
	return system, sb.String()
}

func toCitations(matches []store.Match) []sourceCitation {
	out := make([]sourceCitation, len(matches))
	for i, m := range matches {
		out[i] = sourceCitation{
			DocumentID:    m.DocumentID,
			DocumentTitle: m.DocumentTitle,
			ChunkIndex:    m.ChunkIndex,
			Score:         m.Score,
		}
	}
	return out
}

func topContext(matches []store.Match) string {
	var sb strings.Builder
	for i, m := range matches {
		sb.WriteString(fmt.Sprintf("%d. %s\n", i+1, m.Content))
	}
	return sb.String()
}
