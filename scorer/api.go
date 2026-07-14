package scorer

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RadarEvent is the wire shape pushed over GET /api/v1/radar/connect
// (prd_fraud_final.md §5): SWIPE_OK for approved swipes, SWIPE_FLAGGED for
// review/block.
type RadarEvent struct {
	Type        string   `json:"type"`
	EventID     string   `json:"event_id"`
	CardHash    string   `json:"card_hash"`
	MerchantID  string   `json:"merchant_id"`
	AmountCents int64    `json:"amount_cents"`
	GeoLat      float64  `json:"geo_lat"`
	GeoLng      float64  `json:"geo_lng"`
	Timestamp   int64    `json:"timestamp"`
	RiskScore   int      `json:"risk_score"`
	Decision    string   `json:"decision"`
	Reasons     []string `json:"reasons,omitempty"`
}

func toRadarEvent(swipe IngestedSwipe, decision FraudDecision) RadarEvent {
	eventType := "SWIPE_OK"
	if decision.Decision != DecisionApprove {
		eventType = "SWIPE_FLAGGED"
	}
	return RadarEvent{
		Type:        eventType,
		EventID:     swipe.EventID,
		CardHash:    swipe.CardHash,
		MerchantID:  swipe.MerchantID,
		AmountCents: swipe.AmountCents,
		GeoLat:      swipe.GeoLat,
		GeoLng:      swipe.GeoLng,
		Timestamp:   swipe.Timestamp,
		RiskScore:   decision.RiskScore,
		Decision:    decision.Decision,
		Reasons:     decision.Reasons,
	}
}

func radarEventJSON(swipe IngestedSwipe, decision FraudDecision) []byte {
	body, err := json.Marshal(toRadarEvent(swipe, decision))
	if err != nil {
		// RadarEvent has no unmarshalable fields; this can't happen.
		panic(fmt.Sprintf("marshal RadarEvent: %v", err))
	}
	return body
}

// API serves the REST surface backed by Postgres (prd_fraud_final.md §5):
// live transaction feed, flagged alerts, and dashboard stats.
type API struct {
	Pool *pgxpool.Pool
	Hub  *Hub
}

func (a *API) LiveTransactions(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Pool.Query(r.Context(), `
		SELECT t.event_id, t.card_hash, t.merchant_id, t.amount_cents, t.geo_lat, t.geo_lng, t.occurred_at_ms,
		       COALESCE(d.risk_score, 0), COALESCE(d.decision, 'approve'), COALESCE(d.reasons, ARRAY[]::text[])
		FROM transactions t
		LEFT JOIN fraud_decisions d ON d.event_id = t.event_id
		ORDER BY t.created_at DESC
		LIMIT 50
	`)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	events := []RadarEvent{}
	for rows.Next() {
		var swipe IngestedSwipe
		var decision FraudDecision
		if err := rows.Scan(&swipe.EventID, &swipe.CardHash, &swipe.MerchantID, &swipe.AmountCents,
			&swipe.GeoLat, &swipe.GeoLng, &swipe.Timestamp,
			&decision.RiskScore, &decision.Decision, &decision.Reasons); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		events = append(events, toRadarEvent(swipe, decision))
	}
	writeJSON(w, events)
}

func (a *API) FraudAlerts(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Pool.Query(r.Context(), `
		SELECT t.event_id, t.card_hash, t.merchant_id, t.amount_cents, t.geo_lat, t.geo_lng, t.occurred_at_ms,
		       d.risk_score, d.decision, d.reasons
		FROM fraud_decisions d
		JOIN transactions t ON t.event_id = d.event_id
		WHERE d.decision != 'approve'
		ORDER BY d.created_at DESC
		LIMIT 50
	`)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	events := []RadarEvent{}
	for rows.Next() {
		var swipe IngestedSwipe
		var decision FraudDecision
		if err := rows.Scan(&swipe.EventID, &swipe.CardHash, &swipe.MerchantID, &swipe.AmountCents,
			&swipe.GeoLat, &swipe.GeoLng, &swipe.Timestamp,
			&decision.RiskScore, &decision.Decision, &decision.Reasons); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		events = append(events, toRadarEvent(swipe, decision))
	}
	writeJSON(w, events)
}

// FraudStats is GET /fraud/stats's response shape (prd_fraud_final.md §5):
// live dashboard metrics.
type FraudStats struct {
	TransactionsPerMinute int64   `json:"transactions_per_minute"`
	ReviewRate            float64 `json:"review_rate"`
	BlockRate             float64 `json:"block_rate"`
	TopSignalType         string  `json:"top_signal_type"`
	DeadLetterCount       int64   `json:"dead_letter_count"`
}

func (a *API) Stats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	stats := FraudStats{DeadLetterCount: a.Hub.DeadLetterCount()}

	if err := a.Pool.QueryRow(ctx, `
		SELECT count(*) FROM transactions WHERE created_at >= now() - interval '60 seconds'
	`).Scan(&stats.TransactionsPerMinute); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	var total, reviewed, blocked int64
	if err := a.Pool.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE decision = 'review'),
		       count(*) FILTER (WHERE decision = 'block')
		FROM fraud_decisions
	`).Scan(&total, &reviewed, &blocked); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if total > 0 {
		stats.ReviewRate = float64(reviewed) / float64(total)
		stats.BlockRate = float64(blocked) / float64(total)
	}

	err := a.Pool.QueryRow(ctx, `
		SELECT signal_type FROM fraud_signals
		GROUP BY signal_type ORDER BY count(*) DESC LIMIT 1
	`).Scan(&stats.TopSignalType)
	if err != nil {
		stats.TopSignalType = "" // no signals fired yet - not an error condition.
	}

	writeJSON(w, stats)
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v) //nolint:errcheck
}
