# HOWTOAI.md — how an AI agent should work on SentinelStream

## The loop
1. Read the relevant section of `prd_fraud_final.md` before touching code. If a task isn't covered or contradicts the PRD, stop and flag it.
2. Write a failing test first — for a new signal, write both the "should fire" and "should not fire" cases before implementing.
3. Implement the minimum to pass.
4. Refactor only with tests green.
5. Commit. Daily commits are the cadence (see `GOVERNANCE.md`).

## Ambiguity policy
`prd_fraud_final.md` §10 is the registry of known unknowns (e.g. fixed vs. tunable load-shedding threshold, replay-mode scope). If an ambiguity is already listed, follow the stated assumption. If it's new, add it there rather than silently deciding and moving on.

## Hackathon cut vs. deep cut
Don't pull in Redpanda, OpenTelemetry, or model-based scoring before the hackathon cut (Redis Streams + Go scorer + the five rule-based signals + the GeoHash travel check) is done and demoable. But don't shortcut the centerpiece mechanics: the GeoHash impossible-travel check and the `XLEN`-threshold backpressure must work for real in the MVP, not be stubbed.

## Demo-readiness check
Before calling a milestone done, the live demo (PRD §7 — simulate a BIN attack via `/api/v1/sim/strike`, watch the map cluster red with explainable reasons) must work end-to-end against a running instance. Run it, don't infer it from unit tests.

## When to ask Jimi instead of deciding alone
- Adding a dependency not already named in the PRD's tech stack.
- Changing a signal's definition in a way that changes what counts as fraud (this affects the explainability claim, not just code).
- Changing the watermark window or backpressure threshold semantics.
- Anything in `GOVERNANCE.md`'s approval list.
