package scorer

import (
	"testing"

	"sentinelstream/scorer/geohash"
)

const geohashPrecision4 = 4

func TestCheckImpossibleTravel_FiresOnNYCThenParisSecondsApart(t *testing.T) {
	// Mirrors the PRD §7 demo pattern: same card, NYC then Paris, 4s apart.
	nyc := geohash.Encode(40.7128, -74.0060, geohashPrecision4)
	profile := CardStateProfile{
		CardHash:          "card1",
		LastSeenGeohash:   nyc,
		LastSeenTimestamp: 1_700_000_000_000,
	}
	swipe := IngestedSwipe{
		CardHash:  "card1",
		GeoLat:    48.8566, // Paris
		GeoLng:    2.3522,
		Timestamp: 1_700_000_000_000 + 4_000,
	}

	sig := CheckImpossibleTravel(profile, swipe)

	if sig == nil {
		t.Fatal("expected impossible_travel signal to fire, got nil")
	}
	if sig.SignalType != "impossible_travel" {
		t.Errorf("SignalType = %q, want %q", sig.SignalType, "impossible_travel")
	}
}

func TestCheckImpossibleTravel_NoFireOnFirstSeenCard(t *testing.T) {
	// No prior location recorded yet - nothing to compare against.
	profile := CardStateProfile{CardHash: "card1"}
	swipe := IngestedSwipe{CardHash: "card1", GeoLat: 48.8566, GeoLng: 2.3522, Timestamp: 1_700_000_000_000}

	sig := CheckImpossibleTravel(profile, swipe)

	if sig != nil {
		t.Errorf("expected no signal for first-seen card, got %+v", sig)
	}
}

func TestCheckImpossibleTravel_NoFireOnNormalCommuteNearby(t *testing.T) {
	// Two points ~100m apart, a minute later - ordinary movement within a city.
	start := geohash.Encode(40.7128, -74.0060, geohashPrecision4)
	profile := CardStateProfile{
		CardHash:          "card1",
		LastSeenGeohash:   start,
		LastSeenTimestamp: 1_700_000_000_000,
	}
	swipe := IngestedSwipe{
		CardHash:  "card1",
		GeoLat:    40.7129,
		GeoLng:    -74.0061,
		Timestamp: 1_700_000_000_000 + 60_000,
	}

	sig := CheckImpossibleTravel(profile, swipe)

	if sig != nil {
		t.Errorf("expected no signal for a nearby, same-city movement, got %+v", sig)
	}
}

func TestCheckImpossibleTravel_NoFireWhenEnoughTimeHasPassed(t *testing.T) {
	// NYC then Paris, but 8 hours apart - long enough for an ordinary flight.
	nyc := geohash.Encode(40.7128, -74.0060, geohashPrecision4)
	profile := CardStateProfile{
		CardHash:          "card1",
		LastSeenGeohash:   nyc,
		LastSeenTimestamp: 1_700_000_000_000,
	}
	swipe := IngestedSwipe{
		CardHash:  "card1",
		GeoLat:    48.8566,
		GeoLng:    2.3522,
		Timestamp: 1_700_000_000_000 + 8*60*60*1000,
	}

	sig := CheckImpossibleTravel(profile, swipe)

	if sig != nil {
		t.Errorf("expected no signal when 8h elapsed between distant swipes, got %+v", sig)
	}
}
