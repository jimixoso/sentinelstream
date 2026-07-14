package scorer

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresMerchantStore and PostgresDecisionStore are the production,
// Postgres-backed implementations of MerchantStore/DecisionStore. Like
// ingest's RedisStreamWriter, these aren't unit-tested against a fake -
// they're the real thing, exercised by the docker-compose smoke test
// (HOWTOAI.md: "run it, don't infer it from unit tests"). Consume itself
// stays unit-testable because it depends on the interfaces, not these
// concrete types.

type PostgresMerchantStore struct {
	Pool *pgxpool.Pool
}

func NewPostgresMerchantStore(pool *pgxpool.Pool) *PostgresMerchantStore {
	return &PostgresMerchantStore{Pool: pool}
}

func (s *PostgresMerchantStore) Get(ctx context.Context, id string) (Merchant, error) {
	var m Merchant
	err := s.Pool.QueryRow(ctx, `
		SELECT id, name, category, city, country, latitude, longitude, risk_level
		FROM merchants WHERE id = $1
	`, id).Scan(&m.ID, &m.Name, &m.Category, &m.City, &m.Country, &m.Latitude, &m.Longitude, &m.RiskLevel)
	if err != nil {
		return Merchant{}, fmt.Errorf("query merchant %s: %w", id, err)
	}
	return m, nil
}

type PostgresDecisionStore struct {
	Pool *pgxpool.Pool
}

func NewPostgresDecisionStore(pool *pgxpool.Pool) *PostgresDecisionStore {
	return &PostgresDecisionStore{Pool: pool}
}

func (s *PostgresDecisionStore) SaveIdempotent(ctx context.Context, swipe IngestedSwipe, signals []FraudSignal, decision FraudDecision) (FraudDecision, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return FraudDecision{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op once committed

	var insertedEventID string
	err = tx.QueryRow(ctx, `
		INSERT INTO transactions (event_id, card_hash, merchant_id, amount_cents, geo_lat, geo_lng, channel, occurred_at_ms)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (event_id) DO NOTHING
		RETURNING event_id
	`, swipe.EventID, swipe.CardHash, swipe.MerchantID, swipe.AmountCents, swipe.GeoLat, swipe.GeoLng, swipe.Channel, swipe.Timestamp).Scan(&insertedEventID)

	if errors.Is(err, pgx.ErrNoRows) {
		// Duplicate event_id: the transaction already exists, so this swipe
		// was already scored. Return the previously-persisted decision
		// instead of inserting again (prd_fraud_final.md §4 idempotency).
		existing, ferr := fetchDecision(ctx, tx, swipe.EventID)
		if ferr != nil {
			return FraudDecision{}, ferr
		}
		if cerr := tx.Commit(ctx); cerr != nil {
			return FraudDecision{}, fmt.Errorf("commit tx: %w", cerr)
		}
		return existing, nil
	}
	if err != nil {
		return FraudDecision{}, fmt.Errorf("insert transaction %s: %w", swipe.EventID, err)
	}

	for _, sig := range signals {
		if _, err := tx.Exec(ctx, `
			INSERT INTO fraud_signals (event_id, signal_type, severity, details)
			VALUES ($1, $2, $3, $4)
		`, swipe.EventID, sig.SignalType, sig.Severity, sig.Details); err != nil {
			return FraudDecision{}, fmt.Errorf("insert fraud_signal for %s: %w", swipe.EventID, err)
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO fraud_decisions (event_id, risk_score, decision, reasons)
		VALUES ($1, $2, $3, $4)
	`, swipe.EventID, decision.RiskScore, decision.Decision, decision.Reasons); err != nil {
		return FraudDecision{}, fmt.Errorf("insert fraud_decision for %s: %w", swipe.EventID, err)
	}

	if err := tx.Commit(ctx); err != nil {
		return FraudDecision{}, fmt.Errorf("commit tx: %w", err)
	}
	return decision, nil
}

func fetchDecision(ctx context.Context, tx pgx.Tx, eventID string) (FraudDecision, error) {
	var d FraudDecision
	err := tx.QueryRow(ctx, `
		SELECT risk_score, decision, reasons FROM fraud_decisions WHERE event_id = $1
	`, eventID).Scan(&d.RiskScore, &d.Decision, &d.Reasons)
	if err != nil {
		return FraudDecision{}, fmt.Errorf("query existing decision for %s: %w", eventID, err)
	}
	return d, nil
}
