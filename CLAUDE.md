# CLAUDE.md

This is Claude Code's entry point for the **SentinelStream fraud pipeline** project. The canonical spec lives in [AGENTS.md](./AGENTS.md), process rules in [HOWTOAI.md](./HOWTOAI.md), and boundaries in [GOVERNANCE.md](./GOVERNANCE.md) — read all three before writing code. Don't duplicate their content here.

## Source of truth
- Product/technical spec: `prd_fraud_final.md` — a local planning doc, gitignored and not part of the public repo, but still present in the working copy and still the spec to read before writing code.
- Agent working agreement: `AGENTS.md`
- Workflow loop: `HOWTOAI.md`
- Rules and approval boundaries: `GOVERNANCE.md`

## Non-negotiable: test-driven development
Every behavior change starts with a failing test — especially for scoring logic, where it's tempting to "eyeball" a rule against a few examples instead of writing a test that pins down exactly when a signal should and shouldn't fire. See `HOWTOAI.md` for the loop.

## Claude-specific notes
- Track red → green → refactor explicitly when implementing a new fraud signal or changing the ingestion/backpressure path — these are the parts most likely to silently regress.
- Don't mark a signal "done" without a test for both the positive case (it fires) and a clear negative case (a normal transaction near the threshold does not fire).
- Daily commits are expected (see `GOVERNANCE.md`).
