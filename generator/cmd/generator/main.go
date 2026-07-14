// Command generator continuously POSTs realistic synthetic swipes to the
// ingest service (prd_fraud_final.md §3: "Synthetic transaction generator
// producing realistic fake swipes in real time"), so the live dashboard
// has background traffic to render between demo strikes. It has no test
// file, matching cmd/ingest and cmd/scorer's precedent: this is glue/
// wiring, not logic under test.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

type merchant struct {
	id         string
	lat, lng   float64
	rareWeight bool // crypto / high-risk merchants appear less often
}

// Must match the seed data in scorer/schema.sql - there's no shared
// package between generator and scorer (deliberately separate modules,
// see ingest/types.go's comment on why), so this is a hand-kept mirror.
var merchants = []merchant{
	{id: "merch-grocery-nyc", lat: 40.7359, lng: -73.9911},
	{id: "merch-restaurant-nyc", lat: 40.7191, lng: -73.9973},
	{id: "merch-electronics-sf", lat: 37.7749, lng: -122.4194},
	{id: "merch-travel-par", lat: 48.8566, lng: 2.3522},
	{id: "merch-atm-lon", lat: 51.5074, lng: -0.1278},
	{id: "merch-restaurant-tok", lat: 35.6595, lng: 139.7005},
	{id: "merch-crypto-online", lat: 37.7749, lng: -122.4194, rareWeight: true},
	{id: "merch-highrisk-zone", lat: 0.0, lng: 0.0, rareWeight: true},
}

// Sized so background traffic reads as calm/green rather than accidentally
// tripping velocity_spike (scorer's MaxTxLast60s=5): at ~6 tx/sec spread
// across the pool, each card sees on average well under 1 tx per 60s
// window, leaving velocity_spike to fire only for a deliberate
// POST /api/v1/sim/strike bin_attack burst (prd_fraud_final.md §10).
const cardPoolSize = 300

type swipe struct {
	EventID     string  `json:"event_id"`
	CardHash    string  `json:"card_hash"`
	MerchantID  string  `json:"merchant_id"`
	AmountCents int64   `json:"amount_cents"`
	GeoLat      float64 `json:"geo_lat"`
	GeoLng      float64 `json:"geo_lng"`
	Channel     string  `json:"channel"`
	Timestamp   int64   `json:"timestamp"`
}

func main() {
	ingestURL := envOr("INGEST_URL", "http://localhost:8081/api/v1/stream/ingest")
	client := &http.Client{Timeout: 3 * time.Second}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	cards := buildCardPool()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("generator: sending synthetic swipes to %s", ingestURL)

	seq := 0
	for {
		select {
		case <-ctx.Done():
			log.Print("generator: shutting down")
			return
		default:
		}

		s := randomSwipe(rng, cards, seq)
		seq++

		if err := send(client, ingestURL, s); err != nil {
			log.Printf("generator: send failed: %v", err)
			time.Sleep(500 * time.Millisecond) // backpressure/error backoff
		}

		time.Sleep(time.Duration(120+rng.Intn(100)) * time.Millisecond) // ~5-6 tx/sec
	}
}

func buildCardPool() []string {
	cards := make([]string, cardPoolSize)
	for i := range cards {
		sum := sha256.Sum256([]byte(fmt.Sprintf("synthetic-card-%d", i)))
		cards[i] = hex.EncodeToString(sum[:])
	}
	return cards
}

func randomSwipe(rng *rand.Rand, cards []string, seq int) swipe {
	m := pickMerchant(rng)
	amountCents := int64(500 + rng.Intn(14_500)) // $5-$150 typical
	if rng.Intn(50) == 0 {
		amountCents = int64(100_000 + rng.Intn(150_000)) // occasional large swipe
	}

	return swipe{
		EventID:     fmt.Sprintf("gen-%d-%d", time.Now().UnixNano(), seq),
		CardHash:    cards[rng.Intn(len(cards))],
		MerchantID:  m.id,
		AmountCents: amountCents,
		GeoLat:      m.lat + (rng.Float64()-0.5)*0.01, // small jitter around the merchant
		GeoLng:      m.lng + (rng.Float64()-0.5)*0.01,
		Channel:     "card_present",
		Timestamp:   time.Now().UnixMilli(),
	}
}

func pickMerchant(rng *rand.Rand) merchant {
	for {
		m := merchants[rng.Intn(len(merchants))]
		if !m.rareWeight || rng.Intn(20) == 0 {
			return m
		}
	}
}

func send(client *http.Client, url string, s swipe) error {
	body, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("marshal swipe: %w", err)
	}
	resp, err := client.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("post: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
