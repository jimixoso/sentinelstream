// Package scorer implements SentinelStream's rule-based fraud signals and
// decision combination logic. See prd_fraud_final.md §4 for the data model
// this mirrors and §6 for the risk/handling rationale behind each signal.
package scorer

// Merchant is the counterparty a swipe is made against.
type Merchant struct {
	ID        string
	Name      string
	Category  string // grocery, restaurant, electronics, crypto, travel, atm
	City      string
	Country   string
	Latitude  float64
	Longitude float64
	RiskLevel string
}

// IngestedSwipe is the raw event as it arrives from stream:swipes.
// Timestamp is epoch milliseconds, matching PRD §4.
type IngestedSwipe struct {
	EventID     string
	CardHash    string
	MerchantID  string
	AmountCents int64
	GeoLat      float64
	GeoLng      float64
	Channel     string
	Timestamp   int64
}

// CardStateProfile is the sliding-window state kept per card_hash. In
// production this lives in Redis (PRD §4); here it's the plain input a
// signal function reads, so signal logic stays a pure function of
// (event, prior state) and is trivially testable.
type CardStateProfile struct {
	CardHash          string
	TxCountLast60s    int
	LastSeenGeohash   string
	LastSeenTimestamp int64
}

// FraudSignal is one explainable reason a swipe was flagged.
type FraudSignal struct {
	SignalType string // high_amount, velocity_spike, impossible_travel, blocked_merchant_category, high_risk_country
	Severity   string
	Details    string
}

// Decision values for FraudDecision.Decision.
const (
	DecisionApprove = "approve"
	DecisionReview  = "review"
	DecisionBlock   = "block"
)

// FraudDecision is the final, explainable outcome for a swipe.
// Invariant (AGENTS.md): never Decision != approve with zero Reasons.
type FraudDecision struct {
	RiskScore int
	Decision  string
	Reasons   []string
}
