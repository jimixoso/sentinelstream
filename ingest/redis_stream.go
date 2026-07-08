package ingest

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// RedisStreamWriter is the production StreamWriter, backed by real Redis
// Streams XLEN/XADD calls (prd_fraud_final.md §3: "real consumer-group
// semantics... without standing up Kafka"). It satisfies the same
// interface the handler tests fake, so this is the only place that talks
// to an actual Redis client.
type RedisStreamWriter struct {
	Client *redis.Client
}

func NewRedisStreamWriter(client *redis.Client) *RedisStreamWriter {
	return &RedisStreamWriter{Client: client}
}

func (w *RedisStreamWriter) Len(ctx context.Context, stream string) (int64, error) {
	return w.Client.XLen(ctx, stream).Result()
}

func (w *RedisStreamWriter) Add(ctx context.Context, stream string, swipe Swipe) error {
	values := map[string]interface{}{
		"event_id":     swipe.EventID,
		"card_hash":    swipe.CardHash,
		"merchant_id":  swipe.MerchantID,
		"amount_cents": swipe.AmountCents,
		"geo_lat":      swipe.GeoLat,
		"geo_lng":      swipe.GeoLng,
		"channel":      swipe.Channel,
		"timestamp":    swipe.Timestamp,
	}
	err := w.Client.XAdd(ctx, &redis.XAddArgs{
		Stream: stream,
		Values: values,
	}).Err()
	if err != nil {
		return fmt.Errorf("XADD %s: %w", stream, err)
	}
	return nil
}
