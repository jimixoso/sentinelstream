package scorer

// Severity weights and decision thresholds. Not sourced from the PRD (it
// leaves exact scoring unspecified) - this is a new assumption, tracked
// per HOWTOAI.md's ambiguity policy: add it to prd_fraud_final.md §10
// rather than deciding silently. See that entry for the rationale.
const (
	weightLow    = 10
	weightMedium = 25
	weightHigh   = 50

	thresholdReview = 25
	thresholdBlock  = 75
)

func severityWeight(severity string) int {
	switch severity {
	case "high":
		return weightHigh
	case "medium":
		return weightMedium
	case "low":
		return weightLow
	default:
		return 0
	}
}

// Score combines a swipe's fired signals into a single explainable
// decision. Every reason in the result traces back to a real signal that
// fired - there is no path to decision != approve without at least one
// signal, satisfying the "every decision has a reason" invariant
// (AGENTS.md) by construction.
func Score(signals []FraudSignal) FraudDecision {
	reasons := make([]string, 0, len(signals))
	score := 0
	for _, sig := range signals {
		reasons = append(reasons, sig.SignalType)
		score += severityWeight(sig.Severity)
	}
	if score > 100 {
		score = 100
	}

	decision := DecisionApprove
	switch {
	case score >= thresholdBlock:
		decision = DecisionBlock
	case score >= thresholdReview:
		decision = DecisionReview
	}

	return FraudDecision{
		RiskScore: score,
		Decision:  decision,
		Reasons:   reasons,
	}
}
