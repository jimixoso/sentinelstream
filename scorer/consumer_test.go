package scorer

import (
	"context"
	"errors"
	"testing"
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

type fakeDecisionStore struct {
	saved []IngestedSwipe
}

func (f *fakeDecisionStore) SaveIdempotent(_ context.Context, swipe IngestedSwipe, _ []FraudSignal, decision FraudDecision) (FraudDecision, error) {
	f.saved = append(f.saved, swipe)
	return decision, nil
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
