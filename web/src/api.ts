// Mirrors scorer/api.go's RadarEvent and FraudStats JSON shapes
// (prd_fraud_final.md §5). Kept hand-in-sync with the Go structs since
// there's no shared schema between the Go backend and this frontend.

export const SCORER_URL = import.meta.env.VITE_SCORER_URL ?? "http://localhost:8082";
export const INGEST_URL = import.meta.env.VITE_INGEST_URL ?? "http://localhost:8081";

export interface RadarEvent {
  type: "SWIPE_OK" | "SWIPE_FLAGGED";
  event_id: string;
  card_hash: string;
  merchant_id: string;
  amount_cents: number;
  geo_lat: number;
  geo_lng: number;
  timestamp: number;
  risk_score: number;
  decision: "approve" | "review" | "block";
  reasons?: string[];
}

export interface FraudStats {
  transactions_per_minute: number;
  review_rate: number;
  block_rate: number;
  top_signal_type: string;
  dead_letter_count: number;
}

export async function fetchLiveTransactions(): Promise<RadarEvent[]> {
  const res = await fetch(`${SCORER_URL}/transactions/live`);
  if (!res.ok) throw new Error(`transactions/live: ${res.status}`);
  return res.json();
}

export async function fetchAlerts(): Promise<RadarEvent[]> {
  const res = await fetch(`${SCORER_URL}/fraud/alerts`);
  if (!res.ok) throw new Error(`fraud/alerts: ${res.status}`);
  return res.json();
}

export async function fetchStats(): Promise<FraudStats> {
  const res = await fetch(`${SCORER_URL}/fraud/stats`);
  if (!res.ok) throw new Error(`fraud/stats: ${res.status}`);
  return res.json();
}

export type StrikePattern = "bin_attack" | "impossible_travel";

export async function triggerStrike(pattern: StrikePattern): Promise<void> {
  const res = await fetch(`${INGEST_URL}/api/v1/sim/strike`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ pattern }),
  });
  if (!res.ok) throw new Error(`sim/strike: ${res.status}`);
}

export function radarWebSocketURL(): string {
  return `${SCORER_URL.replace(/^http/, "ws")}/api/v1/radar/connect`;
}
