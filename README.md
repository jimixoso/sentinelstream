# SentinelStream

**[Live demo →](https://sentinelstream-5qls.onrender.com)** (hosted on Render's free tier — sleeps after 15 minutes idle, wakes on the next visit within ~30-60s)

A real-time fraud monitoring pipeline that ingests synthetic card transactions through Redis Streams, scores them with explainable rule-based signals in Go, and broadcasts flagged anomalies to a live map dashboard.

**The pitch:** a "BIN attack" — a script testing thousands of stolen or generated card numbers against a merchant in seconds — needs to be caught in the stream, not in tomorrow's batch report. SentinelStream watches transactions as they happen, scores each one against five explainable signals (never a black-box score), and pushes flagged activity to a live dashboard in real time.

## Architecture

```
generator ──POST──▶ ingest ──XADD──▶ Redis Streams ──XREADGROUP──▶ scorer ──▶ Postgres
 (synthetic swipes)  (HTTP,          (stream:swipes,                 │        (transactions,
                      backpressure)   consumer group)                 │         signals, decisions)
                                                                       ▼
                                                            WebSocket + REST ──▶ React / deck.gl dashboard
```

- **`ingest`** (Go) — `POST /api/v1/stream/ingest`: a fire-and-forget HTTP endpoint that pushes swipes onto a Redis Stream. Sheds load with `429` once the stream's unprocessed backlog crosses a threshold, instead of accepting unbounded queue growth. Also serves `POST /api/v1/sim/strike`, the live-demo trigger for simulated BIN-attack and impossible-travel patterns.
- **`scorer`** (Go) — a real Redis Streams consumer group that runs every swipe through five rule-based signals (`velocity_spike`, `impossible_travel` via GeoHash prefix comparison, `high_amount`, `blocked_merchant_category`, `high_risk_country`), combines them into an explainable decision, persists idempotently to Postgres, and broadcasts the result over WebSocket. Also serves the REST surface (`/transactions/live`, `/fraud/alerts`, `/fraud/stats`).
- **`generator`** (Go) — a standalone synthetic-transaction producer that keeps the dashboard's background traffic alive between demo strikes.
- **`web`** (React + deck.gl/MapLibre) — a live radar map (green dots for approved swipes, pulsing red for flagged ones), a stats bar, an alerts feed, and the "Simulate BIN Attack" / "Simulate Impossible Travel" demo controls.

## What makes this more than a queue with extra steps

- **Watermark ordering** — a late, out-of-order event beyond a card's grace window is routed to a dead-letter path, never silently scored against stale state.
- **Idempotent ingestion** — a duplicate `event_id` returns the already-computed decision instead of re-scoring or double-inserting, enforced at the Postgres layer.
- **Every decision has a reason** — no transaction is flagged without at least one real, named signal attached; explainability is the point, not an afterthought.
- **Real backpressure** — `/ingest` sheds load once the stream's unprocessed backlog crosses a threshold, and the stream is trimmed on acknowledgment so its length reflects actual backlog rather than lifetime volume.

## Tech stack

Go · Redis Streams · PostgreSQL · React · deck.gl / MapLibre GL · WebSockets

## Running it locally

```bash
docker compose up -d                      # Redis + Postgres

cd ingest/cmd/ingest && go run .          # :8081
cd scorer/cmd/scorer && go run .          # :8082 — applies the schema and seeds merchants on startup
cd generator/cmd/generator && go run .    # background traffic

cd web && npm install && npm run dev      # :5173
```

Open `http://localhost:5173`, then hit **Simulate BIN Attack** and watch the map light up.

## Testing

```bash
cd scorer && go test ./...
cd ingest && go test ./...
```

Signal logic, watermark handling, backpressure, and idempotent ingestion are all covered by unit tests. The Redis/Postgres-facing wiring is exercised against a running docker-compose stack rather than mocked.

## Scope

This is a hackathon-cut build: Redis Streams (not Kafka), a single scorer instance, rule-based signals (not a trained model), and synthetic data only — no real bank/card data or PII anywhere in the system. A deep-cut version would swap in durable multi-partition streaming, split the services further, add real load-tested throughput numbers, and layer in observability (traces, metrics, dashboards).
