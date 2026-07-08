package scorer

// WatermarkVerdict is the routing decision for an event relative to a
// card's watermark - how far its sliding-window state has already
// advanced (prd_fraud_final.md §4).
type WatermarkVerdict int

const (
	WatermarkAccept WatermarkVerdict = iota
	WatermarkDeadLetter
)

// Assumption (prd_fraud_final.md §10 open question on tuning): a 60s
// grace window for late-but-still-usable events, matching the velocity
// signal's own 60s sliding window so the two don't disagree about how far
// back "recent" reaches.
const watermarkWindowMs = 60 * 1000

// CheckWatermark decides whether swipe can still be scored against
// profile's state, or whether it arrived too late to trust. An event at
// or after the card's last-seen timestamp is always in-order. A late
// event within the grace window is tolerated (out-of-order delivery
// happens); beyond it, the event is routed to the dead-letter path rather
// than silently scored against state that has already moved on.
func CheckWatermark(profile CardStateProfile, swipe IngestedSwipe) WatermarkVerdict {
	if swipe.Timestamp >= profile.LastSeenTimestamp {
		return WatermarkAccept
	}
	lateness := profile.LastSeenTimestamp - swipe.Timestamp
	if lateness > watermarkWindowMs {
		return WatermarkDeadLetter
	}
	return WatermarkAccept
}
