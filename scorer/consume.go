package scorer

import "context"

// ScoreConfig bundles the tunable thresholds each signal needs. It's a
// parameter, not package constants, so a deployment can change thresholds
// without a code change - see CheckBlockedMerchantCategory's comment for
// the same rationale applied to its blocklist.
type ScoreConfig struct {
	MaxTxLast60s              int
	HighAmountThresholdCents  int64
	BlockedMerchantCategories map[string]bool
	HighRiskCountries         map[string]bool
}

// ConsumeResult is the outcome of running one swipe through the full
// pipeline: watermark check, all five signals, and decision combination.
type ConsumeResult struct {
	// DeadLettered is true when the event arrived beyond the watermark
	// grace window (CheckWatermark) and was never scored or recorded.
	DeadLettered bool
	Decision     FraudDecision
	// Signals is the full set of fired signals Decision was combined from
	// - persistence layers need severity/details, not just the reason
	// strings already folded into Decision.Reasons.
	Signals []FraudSignal
}

// Consume runs swipe through the full scoring pipeline against store's
// sliding-window state for its card, then records the swipe so later
// events see it. This is the orchestration AGENTS.md's replay test
// exercises: it must be a pure function of (event, prior state) so the
// same event log always produces the same decisions.
func Consume(ctx context.Context, store ProfileStore, swipe IngestedSwipe, merchant Merchant, cfg ScoreConfig) (ConsumeResult, error) {
	prior, err := store.Get(ctx, swipe.CardHash, swipe.Timestamp)
	if err != nil {
		return ConsumeResult{}, err
	}

	if CheckWatermark(prior, swipe) == WatermarkDeadLetter {
		return ConsumeResult{DeadLettered: true}, nil
	}

	// TxCountLast60s from the store counts only prior events; the signal
	// means "N transactions in the window including this one," so this
	// swipe itself counts toward its own velocity check.
	scoringProfile := prior
	scoringProfile.TxCountLast60s = prior.TxCountLast60s + 1

	var signals []FraudSignal
	if s := CheckHighAmount(swipe, cfg.HighAmountThresholdCents); s != nil {
		signals = append(signals, *s)
	}
	if s := CheckVelocitySpike(scoringProfile, cfg.MaxTxLast60s); s != nil {
		signals = append(signals, *s)
	}
	if s := CheckImpossibleTravel(prior, swipe); s != nil {
		signals = append(signals, *s)
	}
	if s := CheckBlockedMerchantCategory(merchant, cfg.BlockedMerchantCategories); s != nil {
		signals = append(signals, *s)
	}
	if s := CheckHighRiskCountry(merchant, cfg.HighRiskCountries); s != nil {
		signals = append(signals, *s)
	}

	decision := Score(signals)

	if err := store.Record(ctx, swipe); err != nil {
		return ConsumeResult{}, err
	}

	return ConsumeResult{Decision: decision, Signals: signals}, nil
}
