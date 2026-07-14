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
