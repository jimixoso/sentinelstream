package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/redis/go-redis/v9"
	"sentinelstream/ingest"
)

const (
	streamName                         = "stream:swipes"
	defaultBackpressureThreshold int64 = 15000
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		redisURL = "redis://localhost:6379/0"
	}
	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		log.Fatalf("parse REDIS_URL: %v", err)
	}
	rdb := redis.NewClient(opt)
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Fatalf("redis ping: %v", err)
	}
	defer rdb.Close()

	threshold := defaultBackpressureThreshold
	// Assumption per prd_fraud_final.md §10: threshold is env-tunable, not
	// hard-coded, since the PRD leaves "should it be tunable" open.
	if raw := os.Getenv("BACKPRESSURE_THRESHOLD"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			log.Fatalf("parse BACKPRESSURE_THRESHOLD: %v", err)
		}
		threshold = parsed
	}

	handler := &ingest.Handler{
		Writer:                ingest.NewRedisStreamWriter(rdb),
		Stream:                streamName,
		BackpressureThreshold: threshold,
	}

	strikeHandler := &ingest.StrikeHandler{
		Writer: ingest.NewRedisStreamWriter(rdb),
		Stream: streamName,
	}

	go ingest.StartSyntheticTraffic(ctx, ingest.NewRedisStreamWriter(rdb), streamName, threshold)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok")) //nolint:errcheck
	})
	mux.Handle("POST /api/v1/stream/ingest", handler)
	mux.Handle("POST /api/v1/sim/strike", strikeHandler)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8081"
	}
	log.Printf("SentinelStream ingest listening on :%s (stream=%s, backpressure_threshold=%d)", port, streamName, threshold)
	if err := http.ListenAndServe(":"+port, withCORS(mux)); err != nil {
		log.Fatal(err)
	}
}

// withCORS allows the local React dev server (a different origin) to call
// POST /api/v1/sim/strike directly from the browser's control panel.
// Hackathon-cut: no real origin allowlist, matching the scorer service's
// own withCORS.
func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
