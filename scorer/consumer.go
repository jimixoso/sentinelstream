package scorer

import (
	"context"
	"fmt"
	"time"
)

// defaultRetryBackoff is the pause after a transient ReadGroup error
// (network blip, Redis I/O timeout on the blocking call) before retrying -
// long enough not to hot-loop against a struggling Redis, short enough
// that the radar comes back quickly.
const defaultRetryBackoff = time.Second

// StreamMessage is one parsed event pulled off the stream, paired with its
// Redis Streams message ID for acknowledgment.
type StreamMessage struct {
	ID    string
	Swipe IngestedSwipe
}

// StreamReader is the seam between the scorer's processing loop and Redis
// Streams consumer-group semantics (XREADGROUP/XACK) - mirrors ingest's
// StreamWriter seam so orchestration is testable without a running Redis.
// The production implementation lives in redis_stream_reader.go.
type StreamReader interface {
	// ReadGroup blocks until a batch is available or ctx is done.
	ReadGroup(ctx context.Context) ([]StreamMessage, error)
	Ack(ctx context.Context, ids ...string) error
}

// ResultSink receives the outcome of processing one message. Kept separate
// from persistence so Consumer doesn't need to know about WebSockets -
// cmd/scorer wires a Sink that broadcasts to the radar Hub.
type ResultSink interface {
	Publish(swipe IngestedSwipe, decision FraudDecision)
	PublishDeadLetter(swipe IngestedSwipe)
}

// Consumer ties a StreamReader to the scoring pipeline: pull a batch,
// resolve each swipe's merchant, run Consume, persist, publish, ack.
type Consumer struct {
	Reader    StreamReader
	Profiles  ProfileStore
	Merchants MerchantStore
	Decisions DecisionStore
	Config    ScoreConfig
	Sink      ResultSink
	// RetryBackoff overrides defaultRetryBackoff when set (tests use a
	// short one for speed; production leaves it zero).
	RetryBackoff time.Duration
}

func (c *Consumer) retryBackoff() time.Duration {
	if c.RetryBackoff > 0 {
		return c.RetryBackoff
	}
	return defaultRetryBackoff
}

// ProcessOne runs a single message through the full pipeline: merchant
// resolution, Consume, idempotent persistence (skipped for dead-lettered
// events, which never reach a decision), and publish. Separated from the
// network read loop (Run) so it's unit-testable with fakes, matching this
// repo's TDD posture for real logic while leaving XREADGROUP itself to the
// docker-compose smoke test.
func (c *Consumer) ProcessOne(ctx context.Context, msg StreamMessage) error {
	merchant, err := c.Merchants.Get(ctx, msg.Swipe.MerchantID)
	if err != nil {
		return fmt.Errorf("resolve merchant %s for event %s: %w", msg.Swipe.MerchantID, msg.Swipe.EventID, err)
	}

	result, err := Consume(ctx, c.Profiles, msg.Swipe, merchant, c.Config)
	if err != nil {
		return fmt.Errorf("consume event %s: %w", msg.Swipe.EventID, err)
	}

	if result.DeadLettered {
		c.Sink.PublishDeadLetter(msg.Swipe)
		return nil
	}

	persisted, err := c.Decisions.SaveIdempotent(ctx, msg.Swipe, result.Signals, result.Decision)
	if err != nil {
		return fmt.Errorf("persist decision for event %s: %w", msg.Swipe.EventID, err)
	}

	c.Sink.Publish(msg.Swipe, persisted)
	return nil
}

// Run pulls batches from Reader until ctx is done, processing and
// acknowledging each message. A single message's processing error is
// logged-and-continued via onErr rather than aborting the whole consumer -
// one malformed/unresolvable event must not stall the stream. Likewise a
// ReadGroup error that isn't context cancellation (a transient network
// blip or Redis I/O timeout on the blocking call) is logged and retried
// after a backoff, never fatal - confirmed in production (2026-07-14) that
// treating it as fatal takes the whole radar down over a benign timeout.
// Only ctx cancellation (a deliberate shutdown) stops the loop.
func (c *Consumer) Run(ctx context.Context, onErr func(msg StreamMessage, err error)) error {
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		messages, err := c.Reader.ReadGroup(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if onErr != nil {
				onErr(StreamMessage{}, fmt.Errorf("read group: %w", err))
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(c.retryBackoff()):
			}
			continue
		}

		ackIDs := make([]string, 0, len(messages))
		for _, msg := range messages {
			if err := c.ProcessOne(ctx, msg); err != nil && onErr != nil {
				onErr(msg, err)
			}
			// Ack regardless of processing error: a message that can never
			// be resolved (e.g. unknown merchant) would otherwise block
			// redelivery forever. This is the hackathon-cut tradeoff -
			// a real dead-letter queue for processing failures (distinct
			// from watermark dead-lettering) is a deep-cut item.
			ackIDs = append(ackIDs, msg.ID)
		}
		if len(ackIDs) > 0 {
			if err := c.Reader.Ack(ctx, ackIDs...); err != nil && onErr != nil {
				onErr(StreamMessage{}, fmt.Errorf("ack: %w", err))
			}
		}
	}
}
