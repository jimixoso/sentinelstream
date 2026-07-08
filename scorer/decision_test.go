package scorer

import (
	"reflect"
	"testing"
)

func TestScore_NoSignalsApproves(t *testing.T) {
	decision := Score(nil)

	if decision.Decision != DecisionApprove {
		t.Errorf("Decision = %q, want %q", decision.Decision, DecisionApprove)
	}
	if decision.RiskScore != 0 {
		t.Errorf("RiskScore = %d, want 0", decision.RiskScore)
	}
	if len(decision.Reasons) != 0 {
		t.Errorf("Reasons = %v, want empty", decision.Reasons)
	}
}

func TestScore_SingleHighSeveritySignalReviews(t *testing.T) {
	signals := []FraudSignal{{SignalType: "high_amount", Severity: "high"}}

	decision := Score(signals)

	if decision.Decision != DecisionReview {
		t.Errorf("Decision = %q, want %q", decision.Decision, DecisionReview)
	}
	if !reflect.DeepEqual(decision.Reasons, []string{"high_amount"}) {
		t.Errorf("Reasons = %v, want [high_amount]", decision.Reasons)
	}
}

func TestScore_TwoHighSeveritySignalsBlocks(t *testing.T) {
	signals := []FraudSignal{
		{SignalType: "velocity_spike", Severity: "high"},
		{SignalType: "impossible_travel", Severity: "high"},
	}

	decision := Score(signals)

	if decision.Decision != DecisionBlock {
		t.Errorf("Decision = %q, want %q", decision.Decision, DecisionBlock)
	}
	if !reflect.DeepEqual(decision.Reasons, []string{"velocity_spike", "impossible_travel"}) {
		t.Errorf("Reasons = %v, want [velocity_spike impossible_travel]", decision.Reasons)
	}
}

// Invariant (AGENTS.md): never decision != approve with zero reasons.
// This is a regression guard on Score's own logic, not a property test -
// it pins down that "no signals" can only ever mean "approve".
func TestScore_InvariantNoReasonsMeansApprove(t *testing.T) {
	decision := Score([]FraudSignal{})
	if decision.Decision != DecisionApprove || len(decision.Reasons) != 0 {
		t.Fatalf("invariant violated: decision=%q with %d reasons", decision.Decision, len(decision.Reasons))
	}
}
