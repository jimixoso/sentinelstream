-- SentinelStream Postgres schema (prd_fraud_final.md §4).
--
-- Hackathon-cut scope trim: Cardholder and StreamRun (also named in §4)
-- are not persisted here. Neither is on the read path for the dashboard's
-- core demo (live feed / alerts / stats / BIN-attack strike), and adding
-- them isn't gated by GOVERNANCE.md's approval list - this is a scope
-- call, not a silent omission, tracked here per HOWTOAI's ambiguity
-- policy instead of prd_fraud_final.md §10 since it's schema-only.
--
-- Applied idempotently (CREATE TABLE IF NOT EXISTS) by cmd/scorer/main.go
-- on startup - no separate migration tool for the hackathon cut.

CREATE TABLE IF NOT EXISTS merchants (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    category   TEXT NOT NULL,
    city       TEXT NOT NULL,
    country    TEXT NOT NULL,
    latitude   DOUBLE PRECISION NOT NULL,
    longitude  DOUBLE PRECISION NOT NULL,
    risk_level TEXT NOT NULL DEFAULT 'normal'
);

-- IngestedSwipe, persisted once scored. event_id is the idempotency key:
-- prd_fraud_final.md §4 invariant "duplicate event_id returns the
-- already-computed decision instead of re-scoring."
CREATE TABLE IF NOT EXISTS transactions (
    event_id       TEXT PRIMARY KEY,
    card_hash      TEXT NOT NULL,
    merchant_id    TEXT NOT NULL REFERENCES merchants(id),
    amount_cents   BIGINT NOT NULL,
    geo_lat        DOUBLE PRECISION NOT NULL,
    geo_lng        DOUBLE PRECISION NOT NULL,
    channel        TEXT NOT NULL,
    occurred_at_ms BIGINT NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS transactions_created_at_idx ON transactions (created_at DESC);

CREATE TABLE IF NOT EXISTS fraud_signals (
    id          BIGSERIAL PRIMARY KEY,
    event_id    TEXT NOT NULL REFERENCES transactions(event_id),
    signal_type TEXT NOT NULL,
    severity    TEXT NOT NULL,
    details     TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS fraud_signals_event_id_idx ON fraud_signals (event_id);

-- Invariant (AGENTS.md): every transaction has exactly one decision -
-- enforced by event_id being both the PK here and a FK to transactions.
CREATE TABLE IF NOT EXISTS fraud_decisions (
    event_id   TEXT PRIMARY KEY REFERENCES transactions(event_id),
    risk_score INT NOT NULL,
    decision   TEXT NOT NULL,
    reasons    TEXT[] NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS fraud_decisions_decision_idx ON fraud_decisions (decision);

-- Seed merchants: real cities for a plausible-looking map, but the
-- "high-risk" merchant uses a synthetic country code (XX) rather than
-- naming a real nation as fraud-prone in demo data. Coordinates must stay
-- mirrored with generator/cmd/generator/main.go's merchants list.
--
-- merch-highrisk-zone is deliberately not (0,0): "Null Island" sits
-- exactly on a geohash cell boundary at every precision, so the
-- generator's small per-swipe jitter flipped cells on nearly every visit
-- and falsely tripped impossible_travel (confirmed empirically via the
-- dashboard). (5,5) is safely mid-cell.
INSERT INTO merchants (id, name, category, city, country, latitude, longitude, risk_level) VALUES
    ('merch-grocery-nyc',     'Union Sq Grocery',       'grocery',     'New York',    'US', 40.7359, -73.9911, 'normal'),
    ('merch-restaurant-nyc',  'Little Italy Trattoria',  'restaurant',  'New York',    'US', 40.7191, -73.9973, 'normal'),
    ('merch-electronics-sf',  'Bay Area Electronics',    'electronics', 'San Francisco','US', 37.7749, -122.4194, 'normal'),
    ('merch-travel-par',      'Paris Voyages',           'travel',      'Paris',       'FR', 48.8566, 2.3522, 'normal'),
    ('merch-atm-lon',         'Highstreet ATM',          'atm',         'London',      'GB', 51.5074, -0.1278, 'normal'),
    ('merch-restaurant-tok',  'Shibuya Ramen House',     'restaurant',  'Tokyo',       'JP', 35.6595, 139.7005, 'normal'),
    ('merch-crypto-online',   'QuickCoin Exchange',      'crypto',      'Online',      'US', 37.7749, -122.4194, 'high'),
    ('merch-highrisk-zone',   'Zenith Trading Post',     'electronics', 'Unknown',     'XX', 5.0, 5.0, 'high')
ON CONFLICT (id) DO NOTHING;
