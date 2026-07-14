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

// streamMaxLen bounds the stream's total length so it doesn't grow
// forever - Redis Streams never drop entries on their own; XACK only
// marks a consumer group's PEL, it doesn't remove the entry from the log
// (found in production, 2026-07-14: XLEN kept climbing on pure historical
// volume even with the scorer healthy and fully caught up, eventually
// crossing the 15,000 backpressure threshold on its own). This must stay
// well above BackpressureThreshold (15,000): if it didn't, every XADD
// would auto-trim the stream back under the threshold and backpressure
// would never fire even during a genuine consumer stall, defeating the
// mechanism (prd_fraud_final.md §6). Approximate trimming ("~") is the
// standard idiomatic Redis Streams pattern - it trims whole macro-nodes
// instead of an exact count, which is far cheaper per XADD.
const streamMaxLen = 100_000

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
		MaxLen: streamMaxLen,
		Approx: true,
		Values: values,
	}).Err()
	if err != nil {
		return fmt.Errorf("XADD %s: %w", stream, err)
	}
	return nil
}
