// Package ingest implements POST /api/v1/stream/ingest: the fire-and-forget
// entry point that pushes swipes onto stream:swipes. It never scores
// inline and never touches Postgres - see prd_fraud_final.md §5. It is a
// deliberately separate Go module from /scorer (no shared import), because
// the deep cut (§7) splits these into real separate services that only
// ever talk to each other through the stream.
package ingest

// Swipe is the wire shape for an ingested transaction, matching
// prd_fraud_final.md §4's IngestedSwipe. Timestamp is epoch milliseconds.
type Swipe struct {
	EventID     string  `json:"event_id"`
	CardHash    string  `json:"card_hash"`
	MerchantID  string  `json:"merchant_id"`
	AmountCents int64   `json:"amount_cents"`
	GeoLat      float64 `json:"geo_lat"`
	GeoLng      float64 `json:"geo_lng"`
	Channel     string  `json:"channel"`
	Timestamp   int64   `json:"timestamp"`
}

// Validate reports the first reason this swipe cannot be ingested, or ""
// if it's well-formed. This is intentionally shallow (presence/shape, not
// business rules) - deeper malformed-event handling is the dead-letter
// queue named in prd_fraud_final.md §7 as a deep-cut item.
func (s Swipe) Validate() string {
	if s.EventID == "" {
		return "event_id is required"
	}
	if s.CardHash == "" {
		return "card_hash is required"
	}
	if s.MerchantID == "" {
		return "merchant_id is required"
	}
	if s.AmountCents < 0 {
		return "amount_cents must not be negative"
	}
	if s.Timestamp <= 0 {
		return "timestamp is required"
	}
	return ""
}
