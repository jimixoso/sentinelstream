# GOVERNANCE.md — rules and boundaries for SentinelStream

## Scope control
`prd_fraud_final.md` §3 ("Explicitly out of scope") is binding — no real bank/card data, no real PII, no production ML training, no chargeback/case-management workflows in this project. Adding any of these without amending the PRD first is scope drift, not progress.

## Data and security boundaries
- Synthetic transaction and cardholder data only — `card_hash` is a SHA-256 hash, never a real PAN, and no real PII is ever introduced even as a "realistic" demo touch.
- Secrets (Redis/Postgres credentials) never get committed; use `.env` + `.gitignore`.

## Test gating (non-negotiable)
- No merge to main without passing tests.
- TDD is the development method — a PR adding or changing a fraud signal without a test for both the fire and no-fire case is incomplete.
- Every invariant in `AGENTS.md` (idempotent ingestion, every decision has a reason, watermark ordering, backpressure) must be backed by a test.

## What requires explicit approval (don't decide alone)
- Adding a new dependency or service not already in the PRD's tech stack.
- Changing what any fraud signal detects or how risk scores combine.
- Standing up real card/bank data sources.
- Changing the watermark window or backpressure threshold.
- Deploying to a new public environment.

## Commit cadence
Daily commits are the goal for an active project. A commit should represent a real, tested increment — not a no-op to pad the streak. If there's nothing to commit, that's a signal to re-plan, not to fake progress.

## Quantitative claims
Never state a latency/throughput/detection-rate number as fact unless a real load test or replay test in this repo measured it. PRD §8's numbers are targets to verify, not pre-existing facts.
