package scorer

import (
	"context"
	"sync"

	"sentinelstream/scorer/geohash"
)

// ProfileStore is the seam between the scoring pipeline and the sliding-
// window card state (prd_fraud_final.md §4: CardStateProfile lives in
// Redis, not Postgres, because it needs to be fast, not durable).
// Consume depends on this interface, not a concrete Redis client, so
// orchestration and replay determinism are unit-testable without a running
// Redis - the production Redis-backed implementation is added when the
// scorer is wired to real infrastructure.
type ProfileStore interface {
	// Get returns cardHash's state as of asOfMs: TxCountLast60s counts
	// prior recorded events with Timestamp in [asOfMs-60s, asOfMs], and
	// LastSeenGeohash/LastSeenTimestamp reflect the most recent recorded
	// event regardless of asOfMs. Returns the zero-value CardStateProfile
	// for a card never recorded.
	Get(ctx context.Context, cardHash string, asOfMs int64) (CardStateProfile, error)
	// Record advances cardHash's state to reflect swipe having been
	// accepted (watermark-passed) and scored. LastSeenGeohash/
	// LastSeenTimestamp only advance forward in time - a late-but-within-
	// grace-window event must not roll the watermark clock back (see
	// CheckWatermark).
	Record(ctx context.Context, swipe IngestedSwipe) error
}

const velocityWindowMs = 60 * 1000

// InMemoryProfileStore is a real, non-fake ProfileStore backed by an
// in-process map. It's the store used by the replay test (determinism must
// hold with no real Redis in the loop) and is also usable for local/demo
// runs that don't need a running Redis. The production deep-cut swap is a
// Redis-backed implementation satisfying the same interface.
type InMemoryProfileStore struct {
	mu      sync.Mutex
	history map[string][]IngestedSwipe // append-only per card_hash, in Record order
}

func NewInMemoryProfileStore() *InMemoryProfileStore {
	return &InMemoryProfileStore{history: make(map[string][]IngestedSwipe)}
}

func (s *InMemoryProfileStore) Get(_ context.Context, cardHash string, asOfMs int64) (CardStateProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	events := s.history[cardHash]
	if len(events) == 0 {
		return CardStateProfile{}, nil
	}

	profile := CardStateProfile{CardHash: cardHash}
	for _, e := range events {
		if e.Timestamp >= asOfMs-velocityWindowMs && e.Timestamp <= asOfMs {
			profile.TxCountLast60s++
		}
		if e.Timestamp >= profile.LastSeenTimestamp {
			profile.LastSeenTimestamp = e.Timestamp
			profile.LastSeenGeohash = geohash.Encode(e.GeoLat, e.GeoLng, impossibleTravelGeohashPrecision)
		}
	}
	return profile, nil
}

func (s *InMemoryProfileStore) Record(_ context.Context, swipe IngestedSwipe) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history[swipe.CardHash] = append(s.history[swipe.CardHash], swipe)
	return nil
}
