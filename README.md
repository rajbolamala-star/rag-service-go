# RAG Service in Go

A production-grade **Retrieval-Augmented Generation (RAG)** service built in Go. Ingest documents, embed them into a vector store, and answer questions grounded in your own data using an LLM.

## What is RAG?

Large language models are powerful but have two problems: they don't know your private data, and they hallucinate. **RAG fixes both** — instead of asking the model to answer from memory, you:

1. **Retrieve** the most relevant chunks of your documents (semantic search)
2. **Augment** the prompt with that retrieved context
3. **Generate** an answer grounded in real source material

This service implements the full pipeline in Go.

## Architecture

```
   Ingest Flow:
   ┌──────────┐   ┌─────────┐   ┌───────────┐   ┌──────────────┐
   │ Document │──▶│ Chunker │──▶│ Embedder  │──▶│ Vector Store │
   └──────────┘   └─────────┘   └───────────┘   │ (pgvector)   │
                                                 └──────────────┘

   Query Flow:
   ┌──────────┐   ┌───────────┐   ┌──────────────┐   ┌─────────┐   ┌────────┐
   │ Question │──▶│ Embedder  │──▶│ Vector Search│──▶│ Augment │──▶│  LLM   │
   └──────────┘   └───────────┘   │ (top-k)      │   │ Prompt  │   └────┬───┘
                                  └──────────────┘   └─────────┘        │
                                                                        ▼
                                                              ┌──────────────────┐
                                                              │ Grounded Answer  │
                                                              │ + Source Cites   │
                                                              └──────────────────┘
```

## Features

- **POST /documents** — Ingest a document (chunked, embedded, stored)
- **POST /query** — Ask a question, get an LLM answer grounded in your docs
- **GET /documents** — List ingested documents
- **DELETE /documents/:id** — Remove a document and its chunks
- **GET /health** — Health check
- **GET /metrics** — Prometheus metrics

Key engineering details:

- **Pluggable embedding + LLM providers** — interface-based; swap OpenAI, local models, or a mock for tests
- **Token-aware chunking** — overlapping windows so context isn't cut mid-thought
- **Cosine similarity search** — via `pgvector` with an IVFFlat index
- **Source attribution** — every answer cites which chunks it used
- **Graceful degradation** — if the LLM is down, still return retrieved chunks
- **Mock providers** — full pipeline runs in tests/CI with no API key

## Tech Stack

- **Language:** Go 1.21
- **HTTP:** Gin
- **Vector store:** PostgreSQL + pgvector
- **Embeddings:** OpenAI `text-embedding-3-small` (pluggable)
- **LLM:** OpenAI `gpt-4o-mini` (pluggable)
- **Observability:** Prometheus
- **Deploy:** Docker, docker-compose, Kubernetes

## Getting Started

```bash
# Set your API key (optional — mock provider works without it)
export OPENAI_API_KEY=sk-...

# Run everything
make docker-up

# Ingest a document
curl -X POST http://localhost:8080/documents \
  -H "Content-Type: application/json" \
  -d '{"title":"Go basics","content":"Go is a statically typed compiled language designed at Google..."}'

# Ask a question
curl -X POST http://localhost:8080/query \
  -H "Content-Type: application/json" \
  -d '{"question":"Who designed Go?"}'
```

## Configuration

| Env var | Default | Description |
|---|---|---|
| `PORT` | `8080` | HTTP port |
| `DATABASE_URL` | local pg | Postgres connection string |
| `OPENAI_API_KEY` | _(empty)_ | If empty, mock providers are used |
| `EMBED_MODEL` | `text-embedding-3-small` | Embedding model |
| `LLM_MODEL` | `gpt-4o-mini` | Generation model |
| `TOP_K` | `4` | Chunks retrieved per query |
| `CHUNK_SIZE` | `500` | Target chunk size (tokens approx) |
| `CHUNK_OVERLAP` | `50` | Overlap between chunks |

## Why This Project

RAG is the dominant pattern for putting LLMs into production. This service shows the full pipeline — chunking, embeddings, vector search, prompt augmentation, and grounded generation — built with clean, testable Go and provider interfaces that don't lock you into one vendor.

## Project Structure

```
rag-service-go/
├── cmd/server/         # Entry point
├── internal/
│   ├── api/            # HTTP handlers
│   ├── chunk/          # Document chunking
│   ├── embed/          # Embedding providers (OpenAI + mock)
│   ├── llm/            # LLM providers (OpenAI + mock)
│   ├── store/          # pgvector store
│   └── middleware/     # Logging, metrics
├── deploy/             # Docker + K8s
└── scripts/            # Smoke tests
```

## License

MIT
