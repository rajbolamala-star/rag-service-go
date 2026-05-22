.PHONY: help build test run docker-up docker-down k8s-deploy clean

help:
	@echo "RAG Service - Available targets:"
	@echo "  build        - Build the binary"
	@echo "  test         - Run unit tests"
	@echo "  run          - Run locally (requires Postgres+pgvector)"
	@echo "  docker-up    - Run everything via docker-compose"
	@echo "  docker-down  - Stop docker-compose"
	@echo "  k8s-deploy   - Deploy to Kubernetes"

build:
	go build -o bin/rag-server ./cmd/server

test:
	go test ./... -race -cover

run: build
	./bin/rag-server

docker-up:
	cd deploy/docker && docker-compose up --build

docker-down:
	cd deploy/docker && docker-compose down

k8s-deploy:
	kubectl apply -f deploy/k8s/

clean:
	rm -rf bin/
