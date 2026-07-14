package scorer

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeMerchantStore struct {
	merchants map[string]Merchant
}

func (f *fakeMerchantStore) Get(_ context.Context, id string) (Merchant, error) {
	m, ok := f.merchants[id]
	if !ok {
		return Merchant{}, errors.New("merchant not found")
	}
	return m, nil
}

// fakeDecisionStore is shared by the Run tests, which drive Consumer from
// a background goroutine - the mutex makes concurrent SaveIdempotent calls
// and the test's polling reads race-free.
type fakeDecisionStore struct {
	mu    sync.Mutex
	saved []IngestedSwipe
}

func (f *fakeDecisionStore) SaveIdempotent(_ context.Context, swipe IngestedSwipe, _ []FraudSignal, decision FraudDecision) (FraudDecision, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved = append(f.saved, swipe)
	return decision, nil
}

func (f *fakeDecisionStore) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.saved)
}

type fakeResultSink struct {
	published    []FraudDecision
	deadLettered []IngestedSwipe
}

func (f *fakeResultSink) Publish(_ IngestedSwipe, decision FraudDecision) {
	f.published = append(f.published, decision)
}

func (f *fakeResultSink) PublishDeadLetter(swipe IngestedSwipe) {
	f.deadLettered = append(f.deadLettered, swipe)
}

func newTestConsumer() (*Consumer, *fakeDecisionStore, *fakeResultSink) {
	decisions := &fakeDecisionStore{}
	sink := &fakeResultSink{}
	c := &Consumer{
		Profiles:  NewInMemoryProfileStore(),
		Merchants: &fakeMerchantStore{merchants: map[string]Merchant{"merch-1": {ID: "merch-1", Category: "grocery", Country: "US"}}},
		Decisions: decisions,
		Config: ScoreConfig{
			MaxTxLast60s:              10,
			HighAmountThresholdCents:  100_000,
			BlockedMerchantCategories: map[string]bool{},
			HighRiskCountries:         map[string]bool{},
		},
		Sink: sink,
	}
	return c, decisions, sink
}

func TestConsumer_ProcessOne_PersistsAndPublishesNormalSwipe(t *testing.T) {
	c, decisions, sink := newTestConsumer()
	msg := StreamMessage{
		ID:    "1700000000000-0",
		Swipe: IngestedSwipe{EventID: "evt-1", CardHash: "card-a", MerchantID: "merch-1", AmountCents: 1500, Timestamp: 1_700_000_000_000, GeoLat: 40.71, GeoLng: -74.00},
	}

	if err := c.ProcessOne(context.Background(), msg); err != nil {
		t.Fatalf("ProcessOne returned error: %v", err)
	}

	if len(decisions.saved) != 1 || decisions.saved[0].EventID != "evt-1" {
		t.Errorf("saved = %+v, want one save for evt-1", decisions.saved)
	}
	if len(sink.published) != 1 {
		t.Fatalf("published %d decisions, want 1", len(sink.published))
	}
	if sink.published[0].Decision != DecisionApprove {
		t.Errorf("published decision = %q, want %q", sink.published[0].Decision, DecisionApprove)
	}
	if len(sink.deadLettered) != 0 {
		t.Errorf("deadLettered = %v, want empty", sink.deadLettered)
	}
}

func TestConsumer_ProcessOne_DeadLetteredEventSkipsPersistenceAndPublishesDeadLetter(t *testing.T) {
	c, decisions, sink := newTestConsumer()
	ctx := context.Background()

	must(t, c.Profiles.Record(ctx, IngestedSwipe{CardHash: "card-a", Timestamp: 1_700_000_000_000, GeoLat: 1, GeoLng: 1}))

	lateMsg := StreamMessage{
		ID:    "1699999700000-0",
		Swipe: IngestedSwipe{EventID: "evt-late", CardHash: "card-a", MerchantID: "merch-1", Timestamp: 1_700_000_000_000 - 5*60*1000, GeoLat: 1, GeoLng: 1},
	}

	if err := c.ProcessOne(ctx, lateMsg); err != nil {
		t.Fatalf("ProcessOne returned error: %v", err)
	}

	if len(decisions.saved) != 0 {
		t.Errorf("saved = %+v, want no persistence for a dead-lettered event", decisions.saved)
	}
	if len(sink.published) != 0 {
		t.Errorf("published = %+v, want no publish for a dead-lettered event", sink.published)
	}
	if len(sink.deadLettered) != 1 || sink.deadLettered[0].EventID != "evt-late" {
		t.Errorf("deadLettered = %+v, want one entry for evt-late", sink.deadLettered)
	}
}

func TestConsumer_ProcessOne_UnknownMerchantReturnsError(t *testing.T) {
	c, decisions, sink := newTestConsumer()
	msg := StreamMessage{
		ID:    "1700000000000-0",
		Swipe: IngestedSwipe{EventID: "evt-1", CardHash: "card-a", MerchantID: "no-such-merchant", Timestamp: 1_700_000_000_000},
	}

	if err := c.ProcessOne(context.Background(), msg); err == nil {
		t.Fatal("expected an error for an unresolvable merchant, got nil")
	}
	if len(decisions.saved) != 0 || len(sink.published) != 0 {
		t.Errorf("expected no persistence or publish on merchant-resolution failure; saved=%+v published=%+v", decisions.saved, sink.published)
	}
}

// fakeStreamReader replays a fixed sequence of ReadGroup results (error or
// messages) in order, then blocks on ctx.Done() once exhausted - lets Run
// tests deterministically inject a transient failure without a real
// network.
type fakeStreamReader struct {
	mu      sync.Mutex
	batches []fakeReadResult
	next    int
	acked   []string
}

type fakeReadResult struct {
	messages []StreamMessage
	err      error
}

func (f *fakeStreamReader) ReadGroup(ctx context.Context) ([]StreamMessage, error) {
	f.mu.Lock()
	if f.next < len(f.batches) {
		r := f.batches[f.next]
		f.next++
		f.mu.Unlock()
		return r.messages, r.err
	}
	f.mu.Unlock()
	<-ctx.Done()
	return nil, ctx.Err()
}

func (f *fakeStreamReader) Ack(_ context.Context, ids ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.acked = append(f.acked, ids...)
	return nil
}

// TestConsumer_Run_RetriesTransientReadErrorsInsteadOfExiting pins the bug
// found in production (2026-07-14): a single transient Redis I/O timeout
// on the blocking XREADGROUP call made Run return an error, which
// cmd/scorer's main.go treated as fatal and killed the whole scorer
// process ~15 minutes into a live demo run. A read error that isn't
// context cancellation must be logged and retried, never fatal.
func TestConsumer_Run_RetriesTransientReadErrorsInsteadOfExiting(t *testing.T) {
	c, decisions, _ := newTestConsumer()
	reader := &fakeStreamReader{
		batches: []fakeReadResult{
			{err: errors.New("read tcp [::1]:60598->[::1]:6379: i/o timeout")},
			{messages: []StreamMessage{{
				ID:    "1700000000000-0",
				Swipe: IngestedSwipe{EventID: "evt-recovered", CardHash: "card-a", MerchantID: "merch-1", Timestamp: 1_700_000_000_000},
			}}},
		},
	}
	c.Reader = reader
	c.RetryBackoff = time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var readErrs []error
	done := make(chan error, 1)

	go func() {
		done <- c.Run(ctx, func(_ StreamMessage, err error) {
			mu.Lock()
			readErrs = append(readErrs, err)
			mu.Unlock()
		})
	}()

	deadline := time.Now().Add(2 * time.Second)
	for decisions.count() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the consumer to recover from the transient read error and process the next batch")
		}
		time.Sleep(time.Millisecond)
	}

	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Run returned %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after context cancellation")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(readErrs) != 1 {
		t.Errorf("onErr called %d times, want 1 (the transient read error)", len(readErrs))
	}
}

func TestConsumer_Run_StopsCleanlyOnContextCancellation(t *testing.T) {
	c, _, _ := newTestConsumer()
	c.Reader = &fakeStreamReader{} // no batches - ReadGroup just blocks on ctx.Done()
	c.RetryBackoff = time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx, nil) }()

	time.Sleep(10 * time.Millisecond) // let Run reach the blocking read
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Run returned %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after context cancellation")
	}
}
