# PRD 2: Fraud Pipeline — Live Transaction Radar

## 1. One-liner

A real-time fraud monitoring dashboard for payments teams that streams fake card transactions through a Kafka-style pipeline, scores them for anomalies, and lights up a live radar/map when suspicious activity appears.

## 2. Problem & Target User

* This solves the pain of payment teams needing to see suspicious transactions as they happen, not after a batch report runs hours later.
* Target user: a fraud analyst at a fintech, bank, marketplace, or payments company monitoring card-not-present transactions.
* Existing fraud tools are often black-box dashboards. This project is not trying to beat enterprise fraud models; it is trying to demonstrate a resume-grade streaming system:

  * live transaction ingestion
  * anomaly detection
  * real-time dashboard updates
  * replayable events
  * operational visibility into why a transaction was flagged

## 3. Scope

**In scope (MVP):**

* Generate fake transactions in real time.
* Stream transactions into a backend ingestion endpoint.
* Score transactions with rule-based fraud checks.
* Display a live transaction feed.
* Display flagged transactions in red.
* Show a map/radar dashboard with transactions appearing as they stream in.
* Show fraud reasons, e.g. `velocity_spike`, `impossible_travel`, `high_amount`, `blocked_merchant`.
* Include a demo control panel:

  * start stream
  * pause stream
  * inject fraud burst
  * clear dashboard
* Store transactions and fraud decisions in Postgres.

**Explicitly out of scope:**

* Real bank/card network integrations.

  * Reason: synthetic data is enough to prove the pipeline.
* Real personally identifiable information.

  * Reason: fraud demos should not use sensitive user data.
* Production ML model training.

  * Reason: the hackathon cut should focus on streaming and explainable detection.
* Chargeback workflows.

  * Reason: this is a monitoring/radar tool, not a full fraud operations system.
* Analyst case management.

  * Reason: assigning and resolving fraud cases can be a deep-cut feature.
* Exact geolocation from IP/device fingerprinting.

  * Reason: fake city/lat/lng values are sufficient for demo.

## 4. Core Entities & Data Model

### `Cardholder`

Fields:

* `id`
* `name`
* `home_city`
* `home_country`
* `risk_tier`
* `created_at`

Example:

```json
{
  "id": "cardholder_001",
  "name": "Maya Johnson",
  "home_city": "Austin",
  "home_country": "US",
  "risk_tier": "normal"
}
```

### `Merchant`

Fields:

* `id`
* `name`
* `category`
* `city`
* `country`
* `latitude`
* `longitude`
* `risk_level`

Example merchant categories:

* `grocery`
* `restaurant`
* `electronics`
* `crypto`
* `travel`
* `atm`

### `Transaction`

Fields:

* `id`
* `cardholder_id`
* `merchant_id`
* `amount_cents`
* `currency`
* `city`
* `country`
* `latitude`
* `longitude`
* `channel`
* `created_at`
* `event_id`

Channels:

* `online`
* `in_person`
* `atm`

Invariants:

```text
amount_cents > 0
currency = "USD" for MVP
event_id is globally unique
```

Database constraint:

```sql
UNIQUE (event_id)
```

### `FraudSignal`

Fields:

* `id`
* `transaction_id`
* `signal_type`
* `severity`
* `details`
* `created_at`

Example signal types:

* `high_amount`
* `velocity_spike`
* `impossible_travel`
* `blocked_merchant_category`
* `high_risk_country`
* `many_declines_then_success`

### `FraudDecision`

Fields:

* `id`
* `transaction_id`
* `risk_score`
* `decision`
* `reasons`
* `created_at`

Decision values:

* `approve`
* `review`
* `block`

Invariant:

```text
Every transaction has exactly one fraud decision.
```

### `StreamRun`

Fields:

* `id`
* `status`
* `transactions_generated`
* `fraud_transactions_injected`
* `started_at`
* `stopped_at`

## 5. API / Interface Surface

### `POST /demo/stream/start`

Purpose: start synthetic transaction generation.

Request:

```json
{
  "transactions_per_second": 5,
  "fraud_rate": 0.08
}
```

Response:

```json
{
  "stream_run_id": "run_123",
  "status": "running"
}
```

Idempotent: no.

---

### `POST /demo/stream/stop`

Purpose: stop the synthetic transaction stream.

Request:

```json
{
  "stream_run_id": "run_123"
}
```

Response:

```json
{
  "stream_run_id": "run_123",
  "status": "stopped"
}
```

Idempotent: yes.

How enforced:

* If the stream is already stopped, return the existing stopped state.

---

### `POST /demo/stream/inject-fraud-burst`

Purpose: inject a burst of suspicious transactions for stage demo.

Request:

```json
{
  "stream_run_id": "run_123",
  "pattern": "impossible_travel",
  "count": 20
}
```

Response:

```json
{
  "injected": 20,
  "pattern": "impossible_travel"
}
```

Idempotent: optional.

Can support:

```http
Idempotency-Key: demo-fraud-burst-001
```

---

### `POST /transactions`

Purpose: ingest a transaction event.

Request:

```json
{
  "event_id": "evt_abc123",
  "cardholder_id": "cardholder_001",
  "merchant_id": "merchant_099",
  "amount_cents": 129900,
  "currency": "USD",
  "city": "Lagos",
  "country": "NG",
  "latitude": 6.5244,
  "longitude": 3.3792,
  "channel": "online",
  "created_at": "2026-06-23T17:12:00Z"
}
```

Response:

```json
{
  "transaction_id": "txn_456",
  "risk_score": 92,
  "decision": "review",
  "reasons": ["high_amount", "high_risk_country"]
}
```

Idempotent: yes.

How enforced:

```sql
UNIQUE (event_id)
```

If a duplicate `event_id` arrives, return the already-stored transaction and fraud decision.

---

### `GET /transactions/live`

Purpose: return latest transactions for dashboard feed.

Response:

```json
{
  "transactions": [
    {
      "transaction_id": "txn_456",
      "amount_cents": 129900,
      "merchant_name": "ElectroWorld",
      "city": "Lagos",
      "country": "NG",
      "risk_score": 92,
      "decision": "review",
      "reasons": ["high_amount", "high_risk_country"]
    }
  ]
}
```

---

### `GET /fraud/alerts`

Purpose: return flagged transactions.

Response:

```json
{
  "alerts": [
    {
      "transaction_id": "txn_456",
      "cardholder_id": "cardholder_001",
      "risk_score": 92,
      "decision": "review",
      "reasons": ["high_amount", "high_risk_country"],
      "created_at": "2026-06-23T17:12:00Z"
    }
  ]
}
```

---

### `GET /fraud/stats`

Purpose: show real-time fraud dashboard metrics.

Response:

```json
{
  "transactions_per_minute": 312,
  "review_rate": 0.12,
  "block_rate": 0.03,
  "top_signal": "velocity_spike",
  "p95_scoring_latency_ms": 41
}
```

---

### `WebSocket /ws/transactions`

Purpose: push live transaction events to the frontend.

Message:

```json
{
  "type": "transaction_scored",
  "transaction_id": "txn_456",
  "amount_cents": 129900,
  "merchant_name": "ElectroWorld",
  "latitude": 6.5244,
  "longitude": 3.3792,
  "risk_score": 92,
  "decision": "review",
  "reasons": ["high_amount", "high_risk_country"]
}
```

## 6. Key Technical Risks & Failure Modes

### Risk 1: Stream overwhelms backend

Failure mode:

* Synthetic generator sends more transactions than backend can process.
* Dashboard freezes.

Handling:

* Add rate limit to generator.
* Use a queue between generator and scorer.
* MVP uses bounded in-memory queue.
* Deep cut uses Redpanda/Kafka.

### Risk 2: Duplicate transaction events

Failure mode:

* Event producer retries after timeout and sends same transaction twice.

Handling:

* Require globally unique `event_id`.
* Enforce `UNIQUE (event_id)` in Postgres.
* Duplicate event returns existing fraud decision.

### Risk 3: Dashboard looks fake or static

Failure mode:

* Judges see a table but do not feel the real-time system.

Handling:

* Use WebSocket updates.
* Animate transactions appearing on map.
* Flash risky transactions red.
* Add “Inject Fraud Burst” button.
* Show live counters changing.

### Risk 4: Fraud scoring is too toy-like

Failure mode:

* Project looks like basic if-statements.

Handling:

* Use multiple explainable fraud signals:

  * high amount relative to user history
  * many transactions in short time window
  * impossible travel between two cities
  * risky merchant category
  * unusual country
* Show reasons for every fraud decision.

### Risk 5: Time-window calculations are wrong

Failure mode:

* Velocity spike detection misses recent transactions or double-counts old ones.

Handling:

* MVP queries recent transactions from Postgres by `cardholder_id` and timestamp.
* Deep cut uses streaming window aggregation in Kafka Streams, Flink, or Bytewax.

### Risk 6: WebSocket disconnects

Failure mode:

* Frontend loses live feed.

Handling:

* Frontend auto-reconnects.
* On reconnect, frontend calls `GET /transactions/live` to backfill latest events.

## 7. Two Cuts of the Project

**Hackathon cut (24-48 hrs):**

Build:

* Synthetic transaction generator.
* FastAPI ingestion endpoint.
* Rule-based fraud scorer.
* Postgres transaction store.
* Next.js dashboard.
* WebSocket live feed.
* Map/radar visualization.
* “Inject Fraud Burst” button.

Mocked/hardcoded:

* Cardholders.
* Merchants.
* Locations.
* Fraud labels.
* Real bank/card network data.
* Production ML.

Live demo moment:

1. Start the stream.
2. Dashboard begins filling with live fake transactions.
3. Normal transactions appear neutral.
4. Click “Inject Fraud Burst.”
5. A cluster of red transactions appears on the map.
6. Fraud feed shows reasons:

   * `velocity_spike`
   * `impossible_travel`
   * `high_amount`
7. Live stats update in real time.

This proves the project is more than a static dashboard.

**Deep/resume cut (multi-week, ongoing commits):**

Add:

* Redpanda/Kafka event bus.
* Separate services:

  * transaction generator
  * ingestion API
  * fraud scorer
  * dashboard API
* Durable event replay.
* Sliding-window velocity detection.
* Model-based scoring using scikit-learn or XGBoost.
* Drift monitoring for fraud score distribution.
* Dead-letter queue for malformed events.
* Backpressure handling.
* Load test at 1,000 transactions per second.
* OpenTelemetry traces.
* Grafana dashboard:

  * ingestion latency
  * queue lag
  * fraud scoring p95 latency
  * WebSocket connection count
* Integration tests that replay the same event stream and verify deterministic fraud decisions.

## 8. Success Metrics

### Hackathon cut success

* Judges understand the idea in under 60 seconds.
* Dashboard visibly updates without page refresh.
* Fraud burst creates visible red anomalies on map/feed.
* Every flagged transaction has an explainable reason.
* System handles at least 5 transactions per second during demo.
* WebSocket feed stays connected during the demo.

### Deep/resume cut success

* System handles 1,000 transactions per second locally or in staging.
* Duplicate `event_id`s never create duplicate transactions.
* Fraud scorer p95 latency stays under 100 ms.
* Stream can be replayed to reproduce the same fraud decisions.
* Killing the scorer service does not lose events.
* Malformed events go to a dead-letter queue.
* Dashboard recovers after WebSocket disconnect.

## 9. Tech Stack & Rationale

### Frontend: Next.js + TypeScript

* Fast to build a polished real-time dashboard.
* Good for WebSocket-driven UI.
* Easy deployment on Vercel.

### Visualization: Mapbox GL or Leaflet

* Makes fraud visually obvious.
* Map/radar effect gives a strong hackathon demo.

### Backend: FastAPI + Python

* Fast API development.
* Good for synthetic data generation.
* Easy to implement explainable scoring logic.

### Database: Postgres

* Stores transactions, decisions, and alerts.
* Good for querying recent transaction history during MVP.

### Real-time transport: WebSockets

* Pushes transaction events live to frontend.
* Better demo than polling.

### Event bus, deep cut: Redpanda or Kafka

* Demonstrates resume-grade streaming infrastructure.
* Allows replay, consumer groups, and durable event processing.

### Observability: OpenTelemetry + Prometheus + Grafana

* Shows real system behavior.
* Makes invisible pipeline health visible.

## 10. Open Questions / Assumptions

* Assumption: all data is synthetic.
* Assumption: MVP fraud scoring is rule-based, not ML-based.
* Assumption: `event_id` is globally unique.
* Assumption: dashboard uses fake but realistic merchants and cities.
* Open question: should blocked transactions be shown differently from review transactions?
* Open question: should the demo include a replay mode?
* Open question: should the project prioritize Kafka early, or add it after the hackathon?
* Open question: should alerts become assignable fraud cases in the deep cut?
* Open question: should the ML model be trained on public fraud data later?
