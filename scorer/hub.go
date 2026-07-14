package scorer

import (
	"context"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Hub fans out broadcast messages to every connected radar client
// (GET /api/v1/radar/connect, prd_fraud_final.md §5). It also implements
// ResultSink so a Consumer can publish directly into it without knowing
// about WebSockets.
type Hub struct {
	mu          sync.Mutex
	clients     map[chan []byte]struct{}
	deadLetters atomic.Int64
	// IngestWakeURL, if set, is pinged for as long as a radar client stays
	// connected (see keepIngestAwake) - a deployment where hosts sleep
	// idle services (Render's free tier) only wakes a service on an
	// incoming HTTP request to *that* service. ingest's embedded traffic
	// generator (see ingest/traffic.go) writes to Redis in-process, which
	// isn't an HTTP request to ingest itself, so without this a visitor
	// whose browser only ever talks to scorer's WebSocket would never
	// wake ingest at all.
	IngestWakeURL string
}

func NewHub() *Hub {
	return &Hub{clients: make(map[chan []byte]struct{})}
}

func (h *Hub) register() chan []byte {
	ch := make(chan []byte, 32)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *Hub) unregister(ch chan []byte) {
	h.mu.Lock()
	if _, ok := h.clients[ch]; ok {
		delete(h.clients, ch)
		close(ch)
	}
	h.mu.Unlock()
}

func (h *Hub) broadcast(msg []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.clients {
		select {
		case ch <- msg:
		default:
			// Slow client - drop rather than block the whole broadcast.
			// Frontend backfills via GET /transactions/live on reconnect
			// (prd_fraud_final.md §6).
		}
	}
}

// Publish implements ResultSink.
func (h *Hub) Publish(swipe IngestedSwipe, decision FraudDecision) {
	h.broadcast(radarEventJSON(swipe, decision))
}

// PublishDeadLetter implements ResultSink: no WebSocket event is defined
// for dead-lettered swipes (prd_fraud_final.md §5 only names SWIPE_OK/
// SWIPE_FLAGGED) - hackathon-cut handling is a counter exposed via
// GET /fraud/stats, per AGENTS.md's watermark invariant ("routed to a
// dead-letter metric, never silently scored"), not a full DLQ.
func (h *Hub) PublishDeadLetter(_ IngestedSwipe) {
	h.deadLetters.Add(1)
}

func (h *Hub) DeadLetterCount() int64 {
	return h.deadLetters.Load()
}

// keepIngestAwake pings IngestWakeURL immediately and then periodically
// for as long as ctx is alive (i.e. the client stays connected). One ping
// on connect handles the common case (host was already asleep); the
// repeating ticker covers a visitor who leaves the tab open longer than
// the host's own idle timeout, which would otherwise let ingest fall back
// asleep mid-session even while this dashboard is actively displaying it.
func (h *Hub) keepIngestAwake(ctx context.Context) {
	ping := func() {
		reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, h.IngestWakeURL, nil)
		if err != nil {
			return
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			log.Printf("radar: wake ping to %s failed: %v", h.IngestWakeURL, err)
			return
		}
		resp.Body.Close() //nolint:errcheck
	}

	ping()
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ping()
		}
	}
}

// ServeWS upgrades the request to a WebSocket and streams broadcasts to it
// until the client disconnects or the request context ends.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: []string{"*"}, // hackathon-cut: no real origin allowlist yet.
	})
	if err != nil {
		log.Printf("radar: accept failed: %v", err)
		return
	}
	defer conn.CloseNow() //nolint:errcheck

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	ch := h.register()
	defer h.unregister(ch)

	if h.IngestWakeURL != "" {
		go h.keepIngestAwake(ctx)
	}

	// Detect client disconnect: reads block until the client closes or the
	// connection errors, at which point cancel() unblocks the write loop.
	go func() {
		defer cancel()
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			writeCtx, wcancel := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Write(writeCtx, websocket.MessageText, msg)
			wcancel()
			if err != nil {
				return
			}
		}
	}
}
