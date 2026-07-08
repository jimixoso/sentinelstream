# AGENTS.md — SentinelStream (Fraud Pipeline)

## What this project is
A real-time fraud monitoring pipeline that ingests synthetic transactions through Redis Streams, scores them with explainable rule-based signals, and broadcasts flagged anomalies to a live WebGL dashboard. Full spec: `prd_fraud_final.md`. Read it before writing code.

## Tech stack
- **Redis Streams** — ingestion transport with real consumer-group semantics, without standing up Kafka for the MVP.
- **Go** — scoring consumer, for high concurrency without GC-pause interruptions on the latency-sensitive hot path.
- **PostgreSQL** — durable store for transactions, signals, decisions.
- **React + Deck.gl (WebGL)** — frontend rendering; DOM markers (Leaflet) degrade past a few hundred concurrent points, which this system needs to handle.
- **WebSockets** — push live events to the browser; matches the "real-time" claim.

## Repo structure (target)
```
/generator        synthetic transaction producer
/ingest            HTTP ingestion endpoint -> Redis Streams
/scorer            Go consumer: rule-based signals + GeoHash travel check
/web               React + Deck.gl dashboard
prd_fraud_final.md
```

## How to build & test
- `go test ./...` for the scorer's rule logic and watermark/late-event handling.
- A replay test that feeds a fixed event log through the scorer and asserts deterministic decisions.

## Test-driven development is mandatory
1. **Red** — write a test for the next smallest signal/behavior, confirm it fails for the right reason.
2. **Green** — minimum code to pass.
3. **Refactor** — clean up with tests green.

This project's claim is "explainable, low-latency, correct-under-load fraud detection" — so tests must cover the signal logic (does `impossible_travel` actually fire on the GeoHash-prefix mismatch case and not on a normal commute?), the idempotency of ingestion (`UNIQUE(event_id)`), and the backpressure/load-shedding behavior, not just the happy path of "a transaction got scored."

## Invariants that must always hold (and must always be tested)
- **Idempotent ingestion**: duplicate `event_id` returns the existing decision, never re-scores or double-inserts.
- **Every decision has a reason**: no `FraudDecision` without at least one underlying `FraudSignal` when `decision != approve`.
- **Watermark ordering**: a late, out-of-order event beyond the window is routed to the dead-letter path, never silently scored against a stale state.
- **Backpressure**: once `XLEN` crosses the configured threshold, `/ingest` returns `429` rather than accepting unbounded queue growth.

## Definition of done for any feature
- Tests pass, including at least one concurrency/load-shaped test for ingestion or scoring changes.
- The hackathon-cut vs. deep-cut boundary (PRD §7) is respected.
- No invented latency/throughput numbers — PRD §8's numbers are targets to measure with a real load test, not facts to assert.
