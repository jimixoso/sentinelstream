package scorer

import (
	"fmt"

	"sentinelstream/scorer/geohash"
)

// Assumption (see prd_fraud_final.md §10 open question on impossible_travel
// tuning): geohash prefix length 4 (~cells on the order of tens of km) and
// a 30-minute window. Below this window, a geohash-cell change reads as
// "impossible" because no ordinary trip covers that distance that fast;
// at or beyond it, a long-haul flight is plausible and the signal defers
// to it rather than flag every business traveler.
const (
	impossibleTravelGeohashPrecision = 4
	impossibleTravelWindowMs         = 30 * 60 * 1000
)

// CheckImpossibleTravel fires when a card is used in a geohash cell that
// doesn't share a prefix with its last-seen cell, within a window too
// short for ordinary travel between them. It intentionally never computes
// Haversine distance (prd_fraud_final.md §6: geohash prefix comparison is
// the cheap, common-case-skipping check).
func CheckImpossibleTravel(profile CardStateProfile, swipe IngestedSwipe) *FraudSignal {
	if profile.LastSeenGeohash == "" {
		return nil // no prior location for this card to compare against
	}

	elapsedMs := swipe.Timestamp - profile.LastSeenTimestamp
	if elapsedMs < 0 || elapsedMs >= impossibleTravelWindowMs {
		return nil // out-of-order (handled by watermark logic) or plausibly reachable
	}

	newGeohash := geohash.Encode(swipe.GeoLat, swipe.GeoLng, impossibleTravelGeohashPrecision)
	if geohash.SharesPrefix(newGeohash, profile.LastSeenGeohash, impossibleTravelGeohashPrecision) {
		return nil
	}

	return &FraudSignal{
		SignalType: "impossible_travel",
		Severity:   "high",
		Details: fmt.Sprintf(
			"card moved from geohash %q to %q in %dms",
			profile.LastSeenGeohash, newGeohash, elapsedMs,
		),
	}
}
