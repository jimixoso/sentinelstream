package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"sentinelstream/scorer"
)

const streamName = "stream:swipes"

// Demo-tuned thresholds (prd_fraud_final.md §10: operator-configured
// thresholds, not signal-definition changes - see CheckBlockedMerchantCategory's
// comment for the same rationale). MaxTxLast60s is deliberately low so the
// simulated BIN attack (prd_fraud_final.md §7) visibly trips velocity_spike
// within a few seconds without background generator traffic (spread across
// many distinct cards) ever reaching it by accident.
var scoreConfig = scorer.ScoreConfig{
	MaxTxLast60s:              5,
	HighAmountThresholdCents:  100_000, // $1,000
	BlockedMerchantCategories: map[string]bool{"crypto": true},
	HighRiskCountries:         map[string]bool{"XX": true},
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	redisURL := envOr("REDIS_URL", "redis://localhost:6379/0")
	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		log.Fatalf("parse REDIS_URL: %v", err)
	}
	// go-redis's default ReadTimeout sits close to the XREADGROUP BLOCK
	// duration (NewRedisStreamReader's BlockMs=2000), so an ordinary
	// blocking long-poll could spuriously read as a client-side timeout
	// under load. A generous margin here reduces how often Consumer.Run's
	// retry path even needs to fire (see consumer.go's Run comment for why
	// a timeout there is now non-fatal regardless).
	opt.ReadTimeout = 10 * time.Second
	rdb := redis.NewClient(opt)
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Fatalf("redis ping: %v", err)
	}
	defer rdb.Close()

	databaseURL := envOr("DATABASE_URL", "postgres://sentinelstream:sentinelstream@localhost:5432/sentinelstream")
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		log.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("postgres ping: %v", err)
	}
	if _, err := pool.Exec(ctx, scorer.SchemaSQL); err != nil {
		log.Fatalf("apply schema: %v", err)
	}

	consumerName := envOr("CONSUMER_NAME", "scorer-1")
	reader, err := scorer.NewRedisStreamReader(ctx, rdb, streamName, "scorer-group", consumerName)
	if err != nil {
		log.Fatalf("create consumer group: %v", err)
	}

	hub := scorer.NewHub()
	// Unset locally (both services already run continuously in dev); set
	// in production to ingest's own health endpoint so a visitor's
	// WebSocket connection wakes ingest too - see Hub.IngestWakeURL.
	if ingestURL := os.Getenv("INGEST_URL"); ingestURL != "" {
		hub.IngestWakeURL = ingestURL + "/healthz"
	}
	consumer := &scorer.Consumer{
		Reader:    reader,
		Profiles:  scorer.NewInMemoryProfileStore(), // hackathon-cut: see prd_fraud_final.md §10.
		Merchants: scorer.NewPostgresMerchantStore(pool),
		Decisions: scorer.NewPostgresDecisionStore(pool),
		Config:    scoreConfig,
		Sink:      hub,
	}

	go func() {
		err := consumer.Run(ctx, func(msg scorer.StreamMessage, err error) {
			log.Printf("scorer: processing error (event_id=%s): %v", msg.Swipe.EventID, err)
		})
		if err != nil && ctx.Err() == nil {
			log.Fatalf("consumer loop stopped: %v", err)
		}
	}()

	api := &scorer.API{Pool: pool, Hub: hub}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok")) //nolint:errcheck
	})
	mux.HandleFunc("GET /api/v1/radar/connect", hub.ServeWS)
	mux.HandleFunc("GET /transactions/live", api.LiveTransactions)
	mux.HandleFunc("GET /fraud/alerts", api.FraudAlerts)
	mux.HandleFunc("GET /fraud/stats", api.Stats)

	port := envOr("PORT", "8082")
	log.Printf("SentinelStream scorer listening on :%s (stream=%s, consumer=%s)", port, streamName, consumerName)
	if err := http.ListenAndServe(":"+port, withCORS(mux)); err != nil {
		log.Fatal(err)
	}
}

// withCORS allows the local React dev server (a different origin) to call
// the REST endpoints and open the WebSocket. Hackathon-cut: no real origin
// allowlist, matching Hub.ServeWS's OriginPatterns: []string{"*"}.
func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
