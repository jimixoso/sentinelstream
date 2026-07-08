package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeStreamWriter is an in-memory StreamWriter for exercising the
// handler's request-handling and backpressure logic without a real Redis.
// The real, production XLEN/XADD-backed implementation lives in
// redis_stream.go and is exercised separately in the docker-compose smoke
// test - this fake only isolates handler behavior.
type fakeStreamWriter struct {
	lenToReturn int64
	lenErr      error
	addErr      error
	addCalls    []Swipe
}

func (f *fakeStreamWriter) Len(ctx context.Context, stream string) (int64, error) {
	return f.lenToReturn, f.lenErr
}

func (f *fakeStreamWriter) Add(ctx context.Context, stream string, swipe Swipe) error {
	if f.addErr != nil {
		return f.addErr
	}
	f.addCalls = append(f.addCalls, swipe)
	return nil
}

func validSwipeJSON() []byte {
	swipe := Swipe{
		EventID:     "evt-1",
		CardHash:    "hash-1",
		MerchantID:  "merch-1",
		AmountCents: 5000,
		GeoLat:      40.7128,
		GeoLng:      -74.0060,
		Channel:     "card_present",
		Timestamp:   1_700_000_000_000,
	}
	body, _ := json.Marshal(swipe)
	return body
}

func TestHandler_AcceptsValidSwipe(t *testing.T) {
	writer := &fakeStreamWriter{lenToReturn: 0}
	handler := &Handler{Writer: writer, Stream: "stream:swipes", BackpressureThreshold: 15000}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/stream/ingest", bytes.NewReader(validSwipeJSON()))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusAccepted, rec.Body.String())
	}
	if len(writer.addCalls) != 1 {
		t.Fatalf("Add called %d times, want 1", len(writer.addCalls))
	}
	if writer.addCalls[0].EventID != "evt-1" {
		t.Errorf("Add called with EventID = %q, want %q", writer.addCalls[0].EventID, "evt-1")
	}
}

func TestHandler_RejectsMalformedJSON(t *testing.T) {
	writer := &fakeStreamWriter{lenToReturn: 0}
	handler := &Handler{Writer: writer, Stream: "stream:swipes", BackpressureThreshold: 15000}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/stream/ingest", strings.NewReader("{not json"))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if len(writer.addCalls) != 0 {
		t.Errorf("Add called %d times, want 0 for malformed body", len(writer.addCalls))
	}
}

func TestHandler_RejectsMissingRequiredFields(t *testing.T) {
	writer := &fakeStreamWriter{lenToReturn: 0}
	handler := &Handler{Writer: writer, Stream: "stream:swipes", BackpressureThreshold: 15000}

	swipe := Swipe{CardHash: "hash-1", MerchantID: "merch-1", Timestamp: 1_700_000_000_000} // missing EventID
	body, _ := json.Marshal(swipe)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/stream/ingest", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if len(writer.addCalls) != 0 {
		t.Errorf("Add called %d times, want 0 for invalid swipe", len(writer.addCalls))
	}
}

func TestHandler_BackpressureReturns429AndDoesNotEnqueue(t *testing.T) {
	writer := &fakeStreamWriter{lenToReturn: 15000}
	handler := &Handler{Writer: writer, Stream: "stream:swipes", BackpressureThreshold: 15000}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/stream/ingest", bytes.NewReader(validSwipeJSON()))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusTooManyRequests)
	}
	// The whole point of load-shedding is that it prevents unbounded queue
	// growth - a 429 that still enqueues would defeat the mechanism.
	if len(writer.addCalls) != 0 {
		t.Errorf("Add called %d times, want 0 when over the backpressure threshold", len(writer.addCalls))
	}
}

func TestHandler_AcceptsAtOneBelowThreshold(t *testing.T) {
	writer := &fakeStreamWriter{lenToReturn: 14999}
	handler := &Handler{Writer: writer, Stream: "stream:swipes", BackpressureThreshold: 15000}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/stream/ingest", bytes.NewReader(validSwipeJSON()))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusAccepted)
	}
}

func TestHandler_Returns500WhenLenCheckFails(t *testing.T) {
	writer := &fakeStreamWriter{lenErr: errors.New("redis unavailable")}
	handler := &Handler{Writer: writer, Stream: "stream:swipes", BackpressureThreshold: 15000}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/stream/ingest", bytes.NewReader(validSwipeJSON()))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
}

func TestHandler_Returns500WhenAddFails(t *testing.T) {
	writer := &fakeStreamWriter{lenToReturn: 0, addErr: errors.New("redis unavailable")}
	handler := &Handler{Writer: writer, Stream: "stream:swipes", BackpressureThreshold: 15000}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/stream/ingest", bytes.NewReader(validSwipeJSON()))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
}
