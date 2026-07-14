# PRD: SentinelStream — Real-Time, Explainable Fraud Radar

## 1. One-liner

A real-time fraud monitoring pipeline that ingests synthetic card transactions through Redis Streams, scores them with explainable rule-based signals (including a GeoHash-based impossible-travel check), and broadcasts flagged anomalies to a live WebGL dashboard fast enough to watch a card-testing attack light up as it happens.

## 2. Problem & Target User

* The pain: a fraud/risk team needs to see suspicious activity as it happens, not after a batch job runs. Concrete scenario: a "BIN attack" — a script tests thousands of generated card numbers against a merchant in seconds. A 15-minute batch cron job catches it long after the damage is done; you have to catch velocity and travel anomalies in the stream, before the row even finishes writing to disk.
* Target user: a fraud analyst or risk engineer at a fintech, bank, marketplace, or payments company monitoring card-not-present transactions.
* This project is not trying to beat a production fraud model. It's demonstrating a resume-grade streaming system with explainable decisions:
  * live transaction ingestion under load
  * low-latency anomaly detection
  * real-time dashboard updates
  * every flagged transaction comes with a human-readable reason, not a black-box score
  * replayable events for debugging and testing

## 3. Scope

**In scope (MVP):**
* Synthetic transaction generator producing realistic fake swipes in real time.
* Redis Streams as the ingestion transport (`stream:swipes`), giving real pub/sub + consumer-group semantics without standing up Kafka in a hackathon window.
* A scoring consumer running explainable rule-based checks: `velocity_spike`, `impossible_travel` (via GeoHash comparison, not raw Haversine math), `high_amount`, `blocked_merchant_category`, `high_risk_country`.
* A WebSocket dispatcher pushing `SWIPE_OK` / `SWIPE_FLAGGED` events to the frontend.
* A WebGL-rendered live map (Deck.gl) — normal transactions as fading dots, flagged ones as expanding red ripples. Plain DOM markers (Leaflet) are explicitly avoided because they degrade badly past a few hundred concurrent points.
* A demo control panel: start stream, pause stream, inject a fraud burst (e.g. simulated BIN attack from one IP, or an impossible-travel pair), clear dashboard.
* Postgres persistence of transactions, fraud signals, and decisions for the feed/alerts/stats views.

**Explicitly out of scope:**
* Real bank/card network integration, real PII — synthetic data only; fraud demos should never touch sensitive data.
* Production ML model training — rule-based, explainable heuristics beat a poorly-tuned model for a hackathon demo, and they're easier to reason about and test.
* Chargeback workflows / analyst case management — this is a monitoring radar, not a full fraud-ops system; case management is a plausible deep-cut extension, not MVP.
* Real geolocation from IP/device fingerprinting — fake but plausible city/lat/lng is enough.
* Historical BI/reporting — the system's memory only needs to reason about a recent sliding window, not long-term analytics.

## 4. Core Entities & Data Model

**Cardholder** — `id`, `name`, `home_city`, `home_country`, `risk_tier`, `created_at`.

**Merchant** — `id`, `name`, `category` (`grocery`, `restaurant`, `electronics`, `crypto`, `travel`, `atm`), `city`, `country`, `latitude`, `longitude`, `risk_level`.

**IngestedSwipe** (the raw firehose, what hits Redis Streams) — `event_id` (UUID), `card_hash` (SHA-256, not raw PAN), `merchant_id`, `amount_cents`, `geo_lat`, `geo_lng`, `channel`, `timestamp` (epoch ms).
Invariant: `event_id` globally unique → Postgres `UNIQUE(event_id)`. Duplicate `event_id` returns the already-computed decision instead of re-scoring (idempotent ingestion).

**CardStateProfile** (sliding-window state, lives in Redis, not Postgres — this needs to be fast, not durable) — `card_hash` (key), `tx_count_last_60s`, `last_seen_geohash`, `last_seen_timestamp`.

**FraudSignal** — `id`, `transaction_id`, `signal_type` (`high_amount`, `velocity_spike`, `impossible_travel`, `blocked_merchant_category`, `high_risk_country`), `severity`, `details`, `created_at`.

**FraudDecision** — `id`, `transaction_id`, `risk_score`, `decision` (`approve` | `review` | `block`), `reasons` (list of signal types), `created_at`.
Invariant: every transaction has exactly one decision.

**StreamRun** — `id`, `status`, `transactions_generated`, `fraud_transactions_injected`, `started_at`, `stopped_at`. Tracks demo sessions so the control panel can start/stop/reset cleanly.

**Watermark invariant** (the one that signals real streaming-systems understanding, not just a queue with extra steps): per `card_hash`, an event timestamped at T1 cannot be scored after one timestamped at T2 < T1 has already advanced that card's state past T1's window. A late, out-of-order event beyond the watermark is dropped to a dead-letter metric, never silently scored — this is a deliberate, named decision, not a bug.

## 5. API / Interface Surface

**`POST /api/v1/stream/ingest`** — fire-and-forget. Returns `202 Accepted` immediately; pushes the payload onto `stream:swipes` and does no scoring inline. Idempotent via `UNIQUE(event_id)` downstream.

**`GET /api/v1/radar/connect`** (WebSocket) — pushes `{"type": "SWIPE_OK", ...}` or `{"type": "SWIPE_FLAGGED", "reasons": [...], "risk_score": ..., ...}` to the frontend as the consumer scores events.

**`POST /api/v1/sim/strike`** — the demo trigger.
```json
{
  "pattern": "impossible_travel",
  "card_hash": "abc123",
  "coords_a": [40.71, -74.00],
  "coords_b": [48.85, 2.35],
  "seconds_apart": 4
}
```
Also supports a `bin_attack` pattern: N transactions from one IP/merchant in a tight time window, to demo `velocity_spike`.

**`GET /transactions/live`** — recent transaction feed (used for WebSocket reconnect backfill, see Risk 6 below).

**`GET /fraud/alerts`** — flagged transactions with reasons, for the alerts panel.

**`GET /fraud/stats`** — live dashboard metrics: transactions/minute, review rate, block rate, top signal type. (Latency numbers belong here too, once measured — see §8.)

## 6. Key Technical Risks & Failure Modes

| Risk | Why it's hard | Handling |
|---|---|---|
| Consumer falls behind / OOM | If the scoring consumer stalls while the generator keeps producing, the Redis stream grows unbounded and can crash the container | Explicit backpressure: if `XLEN stream:swipes` crosses a threshold (e.g. 15,000 unprocessed), `/ingest` starts returning `429` (load shedding) until the consumer catches up. This is a concrete, testable mechanism, not "add a rate limit." |
| Impossible-travel calculation is too expensive at volume | Running Haversine distance on every event at high throughput burns CPU | Use GeoHash prefix comparison instead: if the new event's geohash doesn't share a prefix of sufficient length with `last_seen_geohash`, flag it directly — skips floating-point distance math for the common (non-flagged) case. |
| Duplicate transaction events | Producer retries after a timeout and resends the same event | `UNIQUE(event_id)` in Postgres; duplicate returns the existing decision instead of double-processing. |
| Dashboard looks static, not "live" | A table that updates on refresh doesn't read as a real-time system to a judge or interviewer | WebSocket push (not polling) + WebGL rendering that visibly animates points appearing/flagging, not DOM table rows. |
| Scoring looks like toy if-statements | A judge can tell `if amount > 1000: flag` apart from a real signal-based system | Multiple named, explainable signals combined into a single decision with a `reasons` list — the explainability is the point, not an afterthought. |
| WebSocket disconnects mid-demo | Frontend silently loses the live feed | Frontend auto-reconnects and calls `GET /transactions/live` to backfill on reconnect. |
| Late/out-of-order events | A delayed event arrives after its card's window has already advanced | Watermark-based drop to a dead-letter metric (see §4) — explicit, not silent corruption of the sliding window. |

## 7. Two Cuts of the Project

**Hackathon cut (24–48 hrs):**
* Transport: Redis Streams (not a bare in-process channel, not full Kafka — real consumer-group semantics with a `docker run redis`).
* Scoring: Go consumer running the five rule-based signals plus the GeoHash travel check.
* Frontend: Deck.gl/WebGL map, not Leaflet — needs to survive rendering hundreds of points per second without the demo visibly stuttering.
* Mocked: cardholders, merchants, locations are all seeded synthetic data; no real bank/card data.
* **Live demo moment**: the map ticks along with normal green transactions in a few cities. You say "now a leaked card database gets sold on Telegram," and hit **Simulate BIN Attack** (`POST /api/v1/sim/strike` with the `bin_attack` pattern). A cluster of pulsing red transactions erupts from one origin within seconds, the alerts feed fills with `velocity_spike` reasons, and the live stats counter visibly jumps. Optionally also demo the impossible-travel pattern (same card, NYC then Paris 4 seconds apart) to show signal diversity, not just one trick.

**Deep/resume cut (multi-week, ongoing commits):**
* Swap Redis Streams for a dockerized Redpanda (or Kafka) cluster — same consumer-group model, durable replay, multiple consumer instances.
* Split into real separate services: generator, ingestion API, scorer, dashboard API — instead of one process.
* Add a dead-letter queue for malformed events and for watermark-violating late events.
* Load test (k6, vegeta, or a hand-rolled Go generator) at real throughput — measure actual ingestion-to-broadcast latency and packet-drop rate under sustained load, replacing any guessed numbers.
* Sliding-window aggregation via a real stream-processing approach (Kafka Streams, Flink, or Bytewax) instead of ad hoc Redis queries, once correctness is proven at small scale.
* OpenTelemetry traces + Prometheus/Grafana dashboard: ingestion latency, queue lag, scorer p95 latency, WebSocket connection count, dropped-packet count.
* Integration tests that replay a fixed event stream and assert deterministic fraud decisions — proves the scorer is a pure function of (event, prior state), not flaky.
* Optional: swap rule-based scoring for a trained model (XGBoost/scikit-learn) behind the same `FraudDecision` interface, with drift monitoring on the score distribution — only after the rule-based explainable version is solid, not instead of it.

## 8. Success Metrics

**Hackathon cut:**
* A judge understands the pitch in under 60 seconds ("it's a live radar that catches fraud as it happens, and tells you why").
* The dashboard visibly updates with zero page refresh, sustains at least 5 tx/sec during the demo without dropping the WebSocket connection.
* The simulated BIN attack produces visible, clustered red alerts with explainable reasons within a few seconds of triggering it.
* Duplicate `event_id`s never produce duplicate transactions or decisions.

**Deep cut** (targets to measure, not assume up front):
* Run a real load test and report the actual sustained throughput, ingestion-to-broadcast latency (p50/p95), and packet-drop rate under backpressure — whatever those numbers turn out to be, not a number invented before the system is built.
* 100% of injected impossible-travel and velocity-burst patterns are detected in a repeatable test, not just "it worked once on stage."
* Killing the scorer process mid-stream does not lose events (Redis Streams/Redpanda durability + consumer group resumption).
* Malformed or watermark-violating events are routed to the dead-letter path, never silently dropped or silently mis-scored.

## 9. Tech Stack & Rationale

* **Stream transport: Redis Streams (MVP) → Redpanda (deep cut)** — Redis Streams gives real consumer-group semantics with a one-line `docker run`, so the MVP architecture isn't thrown away later; swapping in Redpanda for the deep cut is a transport change, not a redesign.
* **Scoring consumer: Go** — high concurrency without GC pauses interrupting a latency-sensitive hot path; explicit error handling for every malformed/late event.
* **Database: Postgres** — durable store for transactions/signals/decisions and the queryable history the `/fraud/alerts` and `/fraud/stats` endpoints need.
* **Frontend rendering: React + Deck.gl (WebGL)** — DOM-marker libraries (Leaflet, Google Maps markers) visibly degrade past a few hundred concurrent points; this system needs to render hundreds per second without the demo stuttering.
* **Real-time transport to browser: WebSockets** — push, not poll; matches the "live" claim the whole project is making.
* **Observability (deep cut): OpenTelemetry + Prometheus + Grafana** — makes an otherwise invisible pipeline's health (lag, latency, drop rate) visible and demonstrable.

## 10. Open Questions / Assumptions

* Assumption: all transaction and cardholder data is synthetic; no real PII anywhere in the system.
* Assumption: MVP scoring is rule-based and explainable; ML scoring is an optional deep-cut swap behind the same interface, not a requirement.
* Assumption: `event_id` is globally unique and produced by the (synthetic) upstream generator.
* Open question: should blocked transactions be visually/structurally distinct from "review" transactions in the data model, or just a different `decision` value with the same shape?
* Open question: should the demo support a deterministic replay mode (re-run a fixed event log) for repeatable interview demos, separate from the live random generator?
* Open question: at what `XLEN` threshold does load-shedding kick in, and should that threshold be tunable from the control panel for the demo?
* Open question: should fraud alerts become assignable/resolvable "cases" in the deep cut, moving toward a fuller fraud-ops tool, or should that scope stay permanently out?
* Assumption (scorer implementation, 2026-07-08): `impossible_travel` uses geohash prefix length 4 and a 30-minute window — below the window a cell change is flagged, at or beyond it a long-haul flight is assumed plausible and the signal defers. Revisit if a real load test or demo run shows either false positives on real business travel or false negatives on fast fraud.
* Assumption (scorer implementation, 2026-07-08): watermark grace window is 60s, matching the velocity signal's own sliding window, so late-arrival tolerance and "recent" don't disagree with each other.
* Assumption (scorer implementation, 2026-07-08): signal severities carry fixed weights (low=10, medium=25, high=50, capped at 100) and risk_score maps to decision via `>=75` block, `>=25` review, else approve. Untuned — revisit once real/simulated traffic shows whether these thresholds under- or over-flag.
* Assumption (scorer orchestration, 2026-07-13): `ProfileStore.Get`'s 60s velocity window is inclusive on both ends (`[asOfMs-60s, asOfMs]`), and the `Consume` orchestration counts the triggering swipe itself toward `TxCountLast60s` (i.e. `velocity_spike` fires on the *11th* swipe in a window when `MaxTxLast60s=10`, not the 12th). Matches the intuitive framing of the signal ("11 swipes in 60s is suspicious," counting the current one) and mirrors `CheckWatermark`'s own inclusive-at-the-boundary behavior. Pinned by `scorer/consume_test.go`'s `TestConsume_VelocitySpikeCountsTheTriggeringSwipeItself` and the `scorer/replay_test.go` replay log — revisit only if a real load/demo run shows off-by-one flagging at the boundary.
* Assumption (scorer deployment, 2026-07-13): `cmd/scorer` uses `InMemoryProfileStore`, not a Redis-backed one, for the hackathon cut. §4 names Redis for `CardStateProfile` because it needs to be fast, not durable - for a single scorer-process deployment that's an implementation-internal cache, and `ProfileStore` is already an interface (`scorer/profile_store.go`) so swapping in a Redis-backed implementation later is additive, not a rewrite. Tradeoff: state resets on scorer restart. Revisit if the deep cut ever runs more than one scorer consumer instance, which would need shared state.
* Assumption (`POST /api/v1/sim/strike`, 2026-07-13): `velocity_spike` is a per-`card_hash` signal (`CardStateProfile` is keyed by `card_hash`, not `merchant_id`). A literal BIN attack (many distinct stolen card numbers against one merchant) would never trip a per-card signal, so `bin_attack` replays *one* card rapidly instead - still an explainable real fraud pattern (rapid testing of a single compromised card), but not literally "thousands of generated card numbers." `MaxTxLast60s` is set to 5 in `cmd/scorer` specifically so the default 8-event strike burst trips it. Revisit only if a genuine per-merchant velocity signal is added later (a new signal, gated by GOVERNANCE.md's approval list).
* Bug fix, not a scope change (2026-07-14): Redis Streams never drop entries on `XACK` (that only marks a consumer group's PEL, not the underlying log), so `XLEN` was climbing purely from historical volume even with the scorer fully caught up - found in production, on pace to cross the 15,000 backpressure threshold within roughly 30 minutes regardless of consumer health. Fixed at the source: `scorer/redis_stream_reader.go`'s `Ack` now trims the stream (`XTRIM MINID ~`) up through the highest ID it just acked, on every batch - safe because this project has exactly one consumer group on the stream. This makes `XLEN` measure actual unprocessed backlog again, which was always the stated intent (§6's risk table: "if the scoring consumer stalls... `XLEN` crosses a threshold"), not a change to the 15,000 threshold itself (§10's open question on tunability above is untouched). `ingest/redis_stream.go`'s `XADD ... MAXLEN ~ 100,000` is a secondary, coarse safety net in case the scorer is ever down long enough that no acking happens at all - deliberately far above 15,000 so it never masks a genuine stall on its own.
