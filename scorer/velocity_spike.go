package scorer

import "fmt"

// CheckVelocitySpike fires when a card's transaction count in the trailing
// 60s window exceeds maxTxLast60s. The window itself is maintained by the
// caller (Redis-backed CardStateProfile in production); this function only
// judges the count it's handed.
func CheckVelocitySpike(profile CardStateProfile, maxTxLast60s int) *FraudSignal {
	if profile.TxCountLast60s <= maxTxLast60s {
		return nil
	}
	return &FraudSignal{
		SignalType: "velocity_spike",
		Severity:   "high",
		Details:    fmt.Sprintf("tx_count_last_60s=%d exceeds max=%d", profile.TxCountLast60s, maxTxLast60s),
	}
}
