package ingest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStrikeHandler_BinAttackInjectsMultipleEventsOnOneCard(t *testing.T) {
	writer := &fakeStreamWriter{}
	handler := &StrikeHandler{Writer: writer, Stream: "stream:swipes"}

	body, _ := json.Marshal(StrikeRequest{Pattern: "bin_attack", CardHash: "victim-card", Count: 8})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sim/strike", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusAccepted, rec.Body.String())
	}
	if len(writer.addCalls) != 8 {
		t.Fatalf("Add called %d times, want 8", len(writer.addCalls))
	}
	// The demo narrative (prd_fraud_final.md §7) depends on velocity_spike
	// firing, which is a per-card_hash signal - every injected swipe must
	// share the same card so the scorer's sliding window actually trips.
	for i, s := range writer.addCalls {
		if s.CardHash != "victim-card" {
			t.Errorf("swipe %d: CardHash = %q, want %q", i, s.CardHash, "victim-card")
		}
	}
	// event_ids must be distinct or downstream idempotency would collapse
	// the burst into a single transaction.
	seen := map[string]bool{}
	for _, s := range writer.addCalls {
		if seen[s.EventID] {
			t.Errorf("duplicate EventID %q across burst", s.EventID)
		}
		seen[s.EventID] = true
	}
}

func TestStrikeHandler_BinAttackDefaultsCountWhenOmitted(t *testing.T) {
	writer := &fakeStreamWriter{}
	handler := &StrikeHandler{Writer: writer, Stream: "stream:swipes"}

	body, _ := json.Marshal(StrikeRequest{Pattern: "bin_attack"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sim/strike", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusAccepted, rec.Body.String())
	}
	if len(writer.addCalls) == 0 {
		t.Fatal("expected a default nonzero burst count")
	}
}

func TestStrikeHandler_BinAttackCapsExcessiveCount(t *testing.T) {
	writer := &fakeStreamWriter{}
	handler := &StrikeHandler{Writer: writer, Stream: "stream:swipes"}

	body, _ := json.Marshal(StrikeRequest{Pattern: "bin_attack", Count: 10_000})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sim/strike", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if len(writer.addCalls) > maxStrikeCount {
		t.Errorf("Add called %d times, want capped at %d", len(writer.addCalls), maxStrikeCount)
	}
}

func TestStrikeHandler_ImpossibleTravelInjectsTwoEventsOnOneCardWithDistinctCoords(t *testing.T) {
	writer := &fakeStreamWriter{}
	handler := &StrikeHandler{Writer: writer, Stream: "stream:swipes"}

	body, _ := json.Marshal(StrikeRequest{
		Pattern:      "impossible_travel",
		CardHash:     "traveler-card",
		CoordsA:      []float64{40.71, -74.00},
		CoordsB:      []float64{48.85, 2.35},
		SecondsApart: 4,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sim/strike", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusAccepted, rec.Body.String())
	}
	if len(writer.addCalls) != 2 {
		t.Fatalf("Add called %d times, want 2", len(writer.addCalls))
	}
	first, second := writer.addCalls[0], writer.addCalls[1]
	if first.CardHash != "traveler-card" || second.CardHash != "traveler-card" {
		t.Errorf("expected both swipes on traveler-card, got %q and %q", first.CardHash, second.CardHash)
	}
	if first.GeoLat == second.GeoLat && first.GeoLng == second.GeoLng {
		t.Error("expected the two swipes to have distinct coordinates")
	}
	if second.Timestamp-first.Timestamp != 4000 {
		t.Errorf("timestamp gap = %dms, want 4000ms", second.Timestamp-first.Timestamp)
	}
}

func TestStrikeHandler_ImpossibleTravelDefaultsCoordsWhenOmitted(t *testing.T) {
	writer := &fakeStreamWriter{}
	handler := &StrikeHandler{Writer: writer, Stream: "stream:swipes"}

	body, _ := json.Marshal(StrikeRequest{Pattern: "impossible_travel"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sim/strike", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusAccepted, rec.Body.String())
	}
	if len(writer.addCalls) != 2 {
		t.Fatalf("Add called %d times, want 2", len(writer.addCalls))
	}
}

func TestStrikeHandler_ImpossibleTravelRejectsMalformedCoords(t *testing.T) {
	writer := &fakeStreamWriter{}
	handler := &StrikeHandler{Writer: writer, Stream: "stream:swipes"}

	body, _ := json.Marshal(StrikeRequest{Pattern: "impossible_travel", CoordsA: []float64{40.71}})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sim/strike", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if len(writer.addCalls) != 0 {
		t.Errorf("Add called %d times, want 0 for malformed coords", len(writer.addCalls))
	}
}

func TestStrikeHandler_RejectsUnknownPattern(t *testing.T) {
	writer := &fakeStreamWriter{}
	handler := &StrikeHandler{Writer: writer, Stream: "stream:swipes"}

	body, _ := json.Marshal(StrikeRequest{Pattern: "teleport_fraud"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sim/strike", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestStrikeHandler_RejectsMalformedJSON(t *testing.T) {
	writer := &fakeStreamWriter{}
	handler := &StrikeHandler{Writer: writer, Stream: "stream:swipes"}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sim/strike", strings.NewReader("{not json"))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}
