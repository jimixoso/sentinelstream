package ingest

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
)

// StreamWriter is the seam between the HTTP handler and Redis Streams.
// Handler depends on this interface, not a concrete client, so backpressure
// and validation logic are unit-testable without a running Redis - see
// redis_stream.go for the real implementation.
type StreamWriter interface {
	// Len returns the current unprocessed length of stream, i.e. XLEN.
	Len(ctx context.Context, stream string) (int64, error)
	// Add pushes swipe onto stream, i.e. XADD.
	Add(ctx context.Context, stream string, swipe Swipe) error
}

// Handler implements POST /api/v1/stream/ingest (prd_fraud_final.md §5):
// fire-and-forget, no inline scoring, no Postgres access. Idempotency on
// event_id is enforced downstream by the consumer that persists decisions,
// not here - duplicate event_ids are pushed onto the stream like any other
// event.
type Handler struct {
	Writer StreamWriter
	Stream string
	// BackpressureThreshold is the XLEN at or above which /ingest sheds
	// load with 429 instead of accepting (prd_fraud_final.md §6). Crossing
	// is inclusive: a stream already at the threshold is full, not "about
	// to be full".
	BackpressureThreshold int64
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var swipe Swipe
	if err := json.NewDecoder(r.Body).Decode(&swipe); err != nil {
		http.Error(w, "malformed JSON body", http.StatusBadRequest)
		return
	}
	if reason := swipe.Validate(); reason != "" {
		http.Error(w, reason, http.StatusBadRequest)
		return
	}

	ctx := r.Context()

	length, err := h.Writer.Len(ctx, h.Stream)
	if err != nil {
		log.Printf("ingest: XLEN %s failed: %v", h.Stream, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if length >= h.BackpressureThreshold {
		http.Error(w, "stream at capacity, try again shortly", http.StatusTooManyRequests)
		return
	}

	if err := h.Writer.Add(ctx, h.Stream, swipe); err != nil {
		log.Printf("ingest: XADD %s failed: %v", h.Stream, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(map[string]string{
		"event_id": swipe.EventID,
		"status":   "accepted",
	})
}
