#!/usr/bin/env bash
# Smoke test for the RAG service.
# Run after: make docker-up

set -e
BASE="${BASE:-http://localhost:8080}"

echo "=== 1. Health ==="
curl -sS "$BASE/health" | jq .

echo
echo "=== 2. Ingest document ==="
DOC=$(curl -sS -X POST "$BASE/documents" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "Go Language Facts",
    "content": "Go, also known as Golang, is a statically typed compiled programming language designed at Google by Robert Griesemer, Rob Pike, and Ken Thompson. It was publicly announced in November 2009. Go is known for its simplicity, fast compilation, built-in concurrency with goroutines and channels, and garbage collection. It is widely used for backend services, cloud infrastructure, and distributed systems."
  }')
echo "$DOC" | jq .
DOC_ID=$(echo "$DOC" | jq -r .document_id)

echo
echo "=== 3. Ingest second document ==="
curl -sS -X POST "$BASE/documents" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "Kubernetes Facts",
    "content": "Kubernetes is an open-source container orchestration platform originally designed by Google and now maintained by the Cloud Native Computing Foundation. It automates deployment, scaling, and management of containerized applications. Key concepts include pods, deployments, services, and horizontal pod autoscalers."
  }' | jq .

echo
echo "=== 4. List documents ==="
curl -sS "$BASE/documents" | jq .

echo
echo "=== 5. Query: Who designed Go? ==="
curl -sS -X POST "$BASE/query" \
  -H "Content-Type: application/json" \
  -d '{"question":"Who designed the Go programming language?"}' | jq .

echo
echo "=== 6. Query: What is Kubernetes? ==="
curl -sS -X POST "$BASE/query" \
  -H "Content-Type: application/json" \
  -d '{"question":"What is Kubernetes used for?"}' | jq .

echo
echo "=== 7. Delete first document ==="
curl -sS -X DELETE "$BASE/documents/$DOC_ID" | jq .

echo
echo "Done."
