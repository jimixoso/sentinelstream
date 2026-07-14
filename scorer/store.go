package scorer

import "context"

// MerchantStore resolves the merchant a swipe was made at. Consume needs
// this to run CheckBlockedMerchantCategory and CheckHighRiskCountry -
// merchant data is seeded, static reference data (prd_fraud_final.md §3),
// so this is a simple lookup, not a write path.
type MerchantStore interface {
	Get(ctx context.Context, id string) (Merchant, error)
}

// DecisionStore persists a scored swipe. SaveIdempotent is the seam that
// enforces prd_fraud_final.md §4's idempotency invariant: a duplicate
// event_id must return the already-computed decision instead of
// re-scoring or double-inserting.
type DecisionStore interface {
	// SaveIdempotent persists swipe, its signals, and decision on first
	// call for a given event_id. On a duplicate event_id it does not
	// insert again - it returns the decision already persisted for that
	// event_id, which may differ from the decision argument if scoring
	// logic changed between the two calls (the persisted one always wins).
	SaveIdempotent(ctx context.Context, swipe IngestedSwipe, signals []FraudSignal, decision FraudDecision) (FraudDecision, error)
}
