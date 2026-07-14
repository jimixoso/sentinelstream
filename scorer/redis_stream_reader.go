package scorer

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisStreamReader is the production StreamReader, backed by real Redis
// Streams consumer-group semantics (XREADGROUP/XACK). Like ingest's
// RedisStreamWriter, it's the only place that talks to an actual Redis
// client and is exercised by the docker-compose smoke test, not unit
// tests - Consumer.ProcessOne is where the real logic is tested.
type RedisStreamReader struct {
	Client   *redis.Client
	Stream   string
	Group    string
	Consumer string
	// BlockMs is how long XREADGROUP blocks waiting for new entries before
	// returning empty, so Run's loop can periodically check ctx.
	BlockMs int
	// Count caps how many entries one XREADGROUP call returns.
	Count int64
}

// NewRedisStreamReader creates the consumer group (if it doesn't already
// exist) starting from the beginning of the stream ("0"), so a scorer
// restarted mid-demo replays whatever hasn't been acked yet rather than
// silently skipping to only-new entries.
func NewRedisStreamReader(ctx context.Context, client *redis.Client, stream, group, consumer string) (*RedisStreamReader, error) {
	err := client.XGroupCreateMkStream(ctx, stream, group, "0").Err()
	if err != nil && !isBusyGroupErr(err) {
		return nil, fmt.Errorf("XGROUP CREATE %s %s: %w", stream, group, err)
	}
	return &RedisStreamReader{
		Client:   client,
		Stream:   stream,
		Group:    group,
		Consumer: consumer,
		BlockMs:  2000,
		Count:    100,
	}, nil
}

func isBusyGroupErr(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), "BUSYGROUP")
}

func (r *RedisStreamReader) ReadGroup(ctx context.Context) ([]StreamMessage, error) {
	res, err := r.Client.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group:    r.Group,
		Consumer: r.Consumer,
		Streams:  []string{r.Stream, ">"},
		Count:    r.Count,
		Block:    time.Duration(r.BlockMs) * time.Millisecond,
	}).Result()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("XREADGROUP %s/%s: %w", r.Group, r.Stream, err)
	}

	var messages []StreamMessage
	for _, stream := range res {
		for _, entry := range stream.Messages {
			swipe, err := parseSwipe(entry.Values)
			if err != nil {
				// Malformed entry: skip scoring it but still surface the ID
				// so the caller acks it (dropped, not stuck redelivering
				// forever) - full dead-letter routing for malformed events
				// is a deep-cut item (prd_fraud_final.md §7).
				messages = append(messages, StreamMessage{ID: entry.ID})
				continue
			}
			messages = append(messages, StreamMessage{ID: entry.ID, Swipe: swipe})
		}
	}
	return messages, nil
}

// Ack marks ids delivered-and-done, then trims the stream up to the
// highest ID in the batch. Redis Streams never drop an entry on XACK -
// that only clears a consumer group's PEL, not the underlying log - so
// without trimming, XLEN measures lifetime volume ever written, not
// unprocessed backlog. That's a real bug, not a hypothetical: found in
// production (2026-07-14) climbing steadily toward the 15,000
// backpressure threshold purely from historical accumulation, with the
// scorer fully caught up the entire time. This project has exactly one
// consumer group on this stream, so once ids are acked here, nothing
// else needs those entries - trimming past them is safe. ids arrives in
// stream order (ReadGroup preserves it, Consumer.Run appends without
// reordering), so the last element is the batch's highest ID.
func (r *RedisStreamReader) Ack(ctx context.Context, ids ...string) error {
	if err := r.Client.XAck(ctx, r.Stream, r.Group, ids...).Err(); err != nil {
		return fmt.Errorf("XACK %s/%s: %w", r.Group, r.Stream, err)
	}
	if len(ids) == 0 {
		return nil
	}
	maxID := ids[len(ids)-1]
	if err := r.Client.XTrimMinIDApprox(ctx, r.Stream, maxID, 0).Err(); err != nil {
		return fmt.Errorf("XTRIM MINID %s/%s: %w", r.Group, r.Stream, err)
	}
	return nil
}

// parseSwipe reconstructs an IngestedSwipe from XADD's field/value map
// (ingest's RedisStreamWriter.Add writes these same field names). Redis
// returns all values as strings regardless of what type was written.
func parseSwipe(values map[string]interface{}) (IngestedSwipe, error) {
	str := func(key string) (string, error) {
		v, ok := values[key]
		if !ok {
			return "", fmt.Errorf("missing field %q", key)
		}
		s, ok := v.(string)
		if !ok {
			return "", fmt.Errorf("field %q is not a string: %v", key, v)
		}
		return s, nil
	}
	i64 := func(key string) (int64, error) {
		s, err := str(key)
		if err != nil {
			return 0, err
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("field %q is not an int64: %w", key, err)
		}
		return n, nil
	}
	f64 := func(key string) (float64, error) {
		s, err := str(key)
		if err != nil {
			return 0, err
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, fmt.Errorf("field %q is not a float64: %w", key, err)
		}
		return f, nil
	}

	eventID, err := str("event_id")
	if err != nil {
		return IngestedSwipe{}, err
	}
	cardHash, err := str("card_hash")
	if err != nil {
		return IngestedSwipe{}, err
	}
	merchantID, err := str("merchant_id")
	if err != nil {
		return IngestedSwipe{}, err
	}
	channel, err := str("channel")
	if err != nil {
		return IngestedSwipe{}, err
	}
	amountCents, err := i64("amount_cents")
	if err != nil {
		return IngestedSwipe{}, err
	}
	timestamp, err := i64("timestamp")
	if err != nil {
		return IngestedSwipe{}, err
	}
	geoLat, err := f64("geo_lat")
	if err != nil {
		return IngestedSwipe{}, err
	}
	geoLng, err := f64("geo_lng")
	if err != nil {
		return IngestedSwipe{}, err
	}

	return IngestedSwipe{
		EventID:     eventID,
		CardHash:    cardHash,
		MerchantID:  merchantID,
		AmountCents: amountCents,
		GeoLat:      geoLat,
		GeoLng:      geoLng,
		Channel:     channel,
		Timestamp:   timestamp,
	}, nil
}
