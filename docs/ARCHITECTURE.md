# Architecture

## The RAG Pipeline

Retrieval-Augmented Generation has two flows: **ingestion** (offline) and **query** (online).

### Ingestion Flow

1. **Receive** a document (title + content)
2. **Chunk** it into overlapping windows — overlap preserves context across boundaries
3. **Embed** each chunk into a 1536-dim vector
4. **Store** chunks + vectors in PostgreSQL (pgvector extension)

### Query Flow

1. **Embed** the user's question into the same vector space
2. **Search** for the top-k most similar chunks (cosine similarity)
3. **Augment** an LLM prompt with the retrieved chunks as context
4. **Generate** an answer grounded in that context, with source citations

## Design Decisions

### Why interfaces for Embedder and LLM?

```go
type Embedder interface {
    Embed(ctx context.Context, texts []string) ([][]float32, error)
    Name() string
}
```

Provider lock-in is a real risk with LLM apps. By depending on an interface:
- Tests and CI run with `MockEmbedder` / `MockLLM` — no API key, no cost, no flakiness
- Swapping OpenAI for a local model (Ollama, etc.) is a one-line change in `main.go`

### Why overlapping chunks?

If you split a document at a hard boundary, a sentence explaining a key fact
can be cut in half — neither chunk carries the full meaning. A ~10% overlap
window means important context appears whole in at least one chunk.

### Why pgvector instead of a dedicated vector DB?

For small-to-medium workloads, running a separate vector database (Pinecone,
Weaviate, Qdrant) is operational overhead. pgvector keeps everything in the
Postgres you already run, with transactional consistency between documents
and their chunks. The `ivfflat` index keeps similarity search fast.

### Why graceful degradation?

LLM APIs fail — rate limits, timeouts, outages. If generation fails, the
service still returns the retrieved chunks. The user gets the relevant source
material even when the model is unavailable. A RAG service that returns
nothing on LLM failure is fragile.

### Why low temperature (0.2)?

RAG answers should be grounded and factual, not creative. Low temperature
reduces the model's tendency to embellish beyond the provided context.

## Data Model

```
documents
  id          UUID PK
  title       TEXT
  created_at  TIMESTAMPTZ

chunks
  id           BIGSERIAL PK
  document_id  UUID FK -> documents (ON DELETE CASCADE)
  chunk_index  INT
  content      TEXT
  embedding    vector(1536)
```

`ON DELETE CASCADE` means deleting a document cleans up all its chunks
automatically — no orphaned vectors.

## Scaling Notes

- The service is stateless — scale horizontally behind a load balancer
- Embedding is the bottleneck for ingestion; batch chunks per API call
- For large corpora, tune `ivfflat` `lists` parameter and run `ANALYZE`
- Cache frequent query embeddings in Redis to cut latency and API cost

## Future Enhancements

- Streaming responses (Server-Sent Events) for token-by-token answers
- Hybrid search — combine vector similarity with keyword (BM25) ranking
- Re-ranking retrieved chunks with a cross-encoder for better precision
- Per-tenant document isolation for multi-tenant deployments
