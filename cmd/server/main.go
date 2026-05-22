package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/dheerajb/rag-service-go/internal/api"
	"github.com/dheerajb/rag-service-go/internal/embed"
	"github.com/dheerajb/rag-service-go/internal/llm"
	"github.com/dheerajb/rag-service-go/internal/middleware"
	"github.com/dheerajb/rag-service-go/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func main() {
	port := getEnv("PORT", "8080")
	dbURL := getEnv("DATABASE_URL",
		"postgres://rag:rag@localhost:5432/rag?sslmode=disable")
	apiKey := os.Getenv("OPENAI_API_KEY")

	// Init vector store.
	st, err := store.New(dbURL)
	if err != nil {
		log.Fatalf("store init: %v", err)
	}
	defer st.Close()

	// Pick providers. Fall back to mocks when no API key is set —
	// this keeps local dev and CI fully runnable offline.
	var embedder embed.Embedder
	var model llm.LLM
	if apiKey == "" {
		log.Println("OPENAI_API_KEY not set — using mock embedder + LLM")
		embedder = embed.NewMock()
		model = llm.NewMock()
	} else {
		embedder = embed.NewOpenAI(apiKey, getEnv("EMBED_MODEL", ""))
		model = llm.NewOpenAI(apiKey, getEnv("LLM_MODEL", ""))
	}

	cfg := api.Config{
		TopK:         getEnvInt("TOP_K", 4),
		ChunkSize:    getEnvInt("CHUNK_SIZE", 500),
		ChunkOverlap: getEnvInt("CHUNK_OVERLAP", 50),
	}
	h := api.NewHandler(st, embedder, model, cfg)

	r := gin.New()
	r.Use(gin.Recovery(), middleware.StructuredLogger())

	r.GET("/health", h.Health)
	r.GET("/metrics", gin.WrapH(promhttp.Handler()))
	r.POST("/documents", h.IngestDocument)
	r.GET("/documents", h.ListDocuments)
	r.DELETE("/documents/:id", h.DeleteDocument)
	r.POST("/query", h.Query)

	srv := &http.Server{
		Addr:         ":" + port,
		Handler:      r,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 90 * time.Second,
	}

	go func() {
		log.Printf("rag-service listening on :%s", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Println("shutting down...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func getEnv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func getEnvInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
