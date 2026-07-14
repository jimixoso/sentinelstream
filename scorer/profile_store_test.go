package scorer

import (
	"context"
	"testing"
)

func TestInMemoryProfileStore_GetReturnsZeroValueForUnknownCard(t *testing.T) {
	store := NewInMemoryProfileStore()

	profile, err := store.Get(context.Background(), "never-seen", 1_700_000_000_000)
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if profile != (CardStateProfile{}) {
		t.Errorf("Get = %+v, want zero value", profile)
	}
}

func TestInMemoryProfileStore_RecordThenGetReflectsLastSeen(t *testing.T) {
	store := NewInMemoryProfileStore()
	ctx := context.Background()
	swipe := IngestedSwipe{
		CardHash:  "abc",
		GeoLat:    40.7128,
		GeoLng:    -74.0060,
		Timestamp: 1_700_000_000_000,
	}

	if err := store.Record(ctx, swipe); err != nil {
		t.Fatalf("Record returned error: %v", err)
	}

	profile, err := store.Get(ctx, "abc", 1_700_000_000_000)
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if profile.LastSeenTimestamp != swipe.Timestamp {
		t.Errorf("LastSeenTimestamp = %d, want %d", profile.LastSeenTimestamp, swipe.Timestamp)
	}
	wantGeohash := "dr5r" // precision 4, matching impossibleTravelGeohashPrecision
	if profile.LastSeenGeohash != wantGeohash {
		t.Errorf("LastSeenGeohash = %q, want %q", profile.LastSeenGeohash, wantGeohash)
	}
}

func TestInMemoryProfileStore_LastSeenDoesNotRollBackOnLateEvent(t *testing.T) {
	store := NewInMemoryProfileStore()
	ctx := context.Background()

	if err := store.Record(ctx, IngestedSwipe{CardHash: "abc", Timestamp: 1_700_000_010_000, GeoLat: 1, GeoLng: 1}); err != nil {
		t.Fatalf("Record returned error: %v", err)
	}
	// A slightly-late event within the watermark grace window arrives after
	// a later one already advanced state - it must not roll LastSeenTimestamp
	// back, or a subsequent impossible-travel check would compare against a
	// stale location instead of the true most-recent one.
	if err := store.Record(ctx, IngestedSwipe{CardHash: "abc", Timestamp: 1_700_000_005_000, GeoLat: 2, GeoLng: 2}); err != nil {
		t.Fatalf("Record returned error: %v", err)
	}

	profile, err := store.Get(ctx, "abc", 1_700_000_010_000)
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if profile.LastSeenTimestamp != 1_700_000_010_000 {
		t.Errorf("LastSeenTimestamp = %d, want unchanged 1_700_000_010_000", profile.LastSeenTimestamp)
	}
}

func TestInMemoryProfileStore_TxCountLast60s_CountsOnlyPriorEventsWithinWindow(t *testing.T) {
	store := NewInMemoryProfileStore()
	ctx := context.Background()

	// t=0: outside the 60s window as of t=70_000.
	must(t, store.Record(ctx, IngestedSwipe{CardHash: "abc", Timestamp: 0, GeoLat: 1, GeoLng: 1}))
	// t=10_000: inside the window as of t=70_000 (exactly 60s prior).
	must(t, store.Record(ctx, IngestedSwipe{CardHash: "abc", Timestamp: 10_000, GeoLat: 1, GeoLng: 1}))
	// t=65_000: inside the window as of t=70_000.
	must(t, store.Record(ctx, IngestedSwipe{CardHash: "abc", Timestamp: 65_000, GeoLat: 1, GeoLng: 1}))

	profile, err := store.Get(ctx, "abc", 70_000)
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if profile.TxCountLast60s != 2 {
		t.Errorf("TxCountLast60s = %d, want 2", profile.TxCountLast60s)
	}
}

func TestInMemoryProfileStore_TxCountLast60s_IsPerCard(t *testing.T) {
	store := NewInMemoryProfileStore()
	ctx := context.Background()

	must(t, store.Record(ctx, IngestedSwipe{CardHash: "abc", Timestamp: 10_000, GeoLat: 1, GeoLng: 1}))
	must(t, store.Record(ctx, IngestedSwipe{CardHash: "xyz", Timestamp: 10_000, GeoLat: 1, GeoLng: 1}))

	profile, err := store.Get(ctx, "abc", 10_000)
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if profile.TxCountLast60s != 1 {
		t.Errorf("TxCountLast60s = %d, want 1 (card xyz's event must not count toward abc)", profile.TxCountLast60s)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
