package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"math/rand"
	"time"
)

// StartSyntheticTraffic runs until ctx is done, writing realistic random
// swipes straight onto writer/stream at roughly 5-6/sec - folded in from
// what used to be a standalone generator process (2026-07-14 deployment
// work). A standalone process has no HTTP surface of its own, so it can
// never participate in Render's free-tier "sleep when idle, wake on the
// next request" behavior; embedding it here means the one visitor
// request that wakes /ingest also resumes the background traffic, with
// no separate always-on worker to pay for. Writes go directly through
// the same StreamWriter the HTTP handler uses - no self-HTTP round trip.
func StartSyntheticTraffic(ctx context.Context, writer StreamWriter, stream string, backpressureThreshold int64) {
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	cards := buildCardPool(rng)
	log.Printf("traffic: generating synthetic swipes onto %s", stream)

	seq := 0
	for {
		select {
		case <-ctx.Done():
			log.Print("traffic: shutting down")
			return
		default:
		}

		// Respect the same backpressure signal /ingest's HTTP handler
		// enforces - the embedded generator must not be the thing that
		// keeps a stalled stream full (see Handler.ServeHTTP).
		length, err := writer.Len(ctx, stream)
		if err != nil {
			log.Printf("traffic: XLEN check failed: %v", err)
			sleepOrDone(ctx, time.Second)
			continue
		}
		if length >= backpressureThreshold {
			sleepOrDone(ctx, time.Second)
			continue
		}

		swipe := randomTrafficSwipe(rng, cards, seq)
		seq++
		if err := writer.Add(ctx, stream, swipe); err != nil {
			log.Printf("traffic: add failed: %v", err)
			sleepOrDone(ctx, 500*time.Millisecond)
			continue
		}

		sleepOrDone(ctx, time.Duration(120+rng.Intn(100))*time.Millisecond) // ~5-6 tx/sec
	}
}

func sleepOrDone(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

type trafficMerchant struct {
	id         string
	lat, lng   float64
	rareWeight bool // crypto / high-risk merchants appear less often
}

// Must match the seed data in scorer/schema.sql - there's no shared
// package between ingest and scorer (deliberately separate modules, see
// this file's header and the deep-cut note in AGENTS.md), so this is a
// hand-kept mirror.
var trafficMerchants = []trafficMerchant{
	{id: "merch-grocery-nyc", lat: 40.7359, lng: -73.9911},
	{id: "merch-restaurant-nyc", lat: 40.7191, lng: -73.9973},
	{id: "merch-electronics-sf", lat: 37.7749, lng: -122.4194},
	{id: "merch-travel-par", lat: 48.8566, lng: 2.3522},
	{id: "merch-atm-lon", lat: 51.5074, lng: -0.1278},
	{id: "merch-restaurant-tok", lat: 35.6595, lng: 139.7005},
	{id: "merch-crypto-online", lat: 37.7749, lng: -122.4194, rareWeight: true},
	// Not (0,0): "Null Island" sits exactly on a geohash cell boundary at
	// every precision, so any jitter at all flips the cell and falsely
	// trips impossible_travel (confirmed empirically - see
	// randomTrafficSwipe's jitter comment for the same class of bug).
	// (5,5) is mid-cell.
	{id: "merch-highrisk-zone", lat: 5.0, lng: 5.0, rareWeight: true},
}

// Sized so background traffic reads as calm/green rather than accidentally
// tripping velocity_spike (scorer's MaxTxLast60s=5): at ~6 tx/sec spread
// across the pool, each card sees on average well under 1 tx per 60s
// window, leaving velocity_spike to fire only for a deliberate
// POST /api/v1/sim/strike bin_attack burst (prd_fraud_final.md §10).
const trafficCardPoolSize = 300

// syntheticCard pairs a card_hash with a fixed home merchant. Cards don't
// pick a fresh random merchant per swipe: with the pool small enough
// relative to throughput that the same card gets redrawn often (by
// design, for velocity_spike background-safety), redrawing a random
// merchant every time made the same card "teleport" between continents
// within the impossible_travel window on nearly every repeat draw,
// flooding the feed with false-positive impossible_travel instead of a
// calm background. A fixed home merchant per card is both more realistic
// (people mostly shop near home) and leaves impossible_travel to fire
// only from a deliberate strike, matching the demo narrative.
type syntheticCard struct {
	hash string
	home trafficMerchant
}

func buildCardPool(rng *rand.Rand) []syntheticCard {
	cards := make([]syntheticCard, trafficCardPoolSize)
	for i := range cards {
		sum := sha256.Sum256([]byte(fmt.Sprintf("synthetic-card-%d", i)))
		cards[i] = syntheticCard{hash: hex.EncodeToString(sum[:]), home: pickTrafficMerchant(rng)}
	}
	return cards
}

func randomTrafficSwipe(rng *rand.Rand, cards []syntheticCard, seq int) Swipe {
	card := cards[rng.Intn(len(cards))]
	amountCents := int64(500 + rng.Intn(14_500)) // $5-$150 typical
	if rng.Intn(50) == 0 {
		amountCents = int64(100_000 + rng.Intn(150_000)) // occasional large swipe
	}

	return Swipe{
		EventID:     fmt.Sprintf("gen-%d-%d", time.Now().UnixNano(), seq),
		CardHash:    card.hash,
		MerchantID:  card.home.id,
		AmountCents: amountCents,
		// Jitter only needs to visually separate dots on the map, not be
		// geographically realistic - it must stay well inside a geohash-4
		// cell (tens of km) or it can flip a card's cell between swipes and
		// falsely trip impossible_travel. 0.001 deg (~110m) does that even
		// for a home merchant that happens to sit near a cell boundary
		// (confirmed empirically: merch-atm-lon flips cells around a
		// +/-0.0035 deg offset from its declared coordinate, well outside
		// this range).
		GeoLat:    card.home.lat + (rng.Float64()-0.5)*0.001,
		GeoLng:    card.home.lng + (rng.Float64()-0.5)*0.001,
		Channel:   "card_present",
		Timestamp: time.Now().UnixMilli(),
	}
}

func pickTrafficMerchant(rng *rand.Rand) trafficMerchant {
	for {
		m := trafficMerchants[rng.Intn(len(trafficMerchants))]
		if !m.rareWeight || rng.Intn(20) == 0 {
			return m
		}
	}
}
