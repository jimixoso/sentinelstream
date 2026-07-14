import { useEffect, useState } from "react";
import { fetchStats, type FraudStats } from "../api";
import type { ConnectionStatus } from "../useRadarSocket";

const POLL_MS = 2000;

export function StatsBar({ status }: { status: ConnectionStatus }) {
  const [stats, setStats] = useState<FraudStats | null>(null);

  useEffect(() => {
    let cancelled = false;
    async function poll() {
      try {
        const s = await fetchStats();
        if (!cancelled) setStats(s);
      } catch {
        // Endpoint transiently unreachable - keep the last known values on
        // screen rather than blanking the dashboard.
      }
    }
    poll();
    const id = setInterval(poll, POLL_MS);
    return () => {
      cancelled = true;
      clearInterval(id);
    };
  }, []);

  return (
    <div className="stats-bar">
      <div className="brand">
        <span className="brand-mark" aria-hidden="true" />
        SentinelStream
        <span className={`conn-badge conn-${status}`}>
          <span className="conn-dot" aria-hidden="true" />
          {status === "open" ? "live" : status === "connecting" ? "connecting" : "reconnecting"}
        </span>
      </div>

      <div className="stat-tiles">
        <StatTile label="Tx / min" value={stats ? stats.transactions_per_minute.toString() : "—"} tone="neutral" />
        <StatTile
          label="Review rate"
          value={stats ? formatPct(stats.review_rate) : "—"}
          tone="warning"
        />
        <StatTile label="Block rate" value={stats ? formatPct(stats.block_rate) : "—"} tone="critical" />
        <StatTile label="Top signal" value={stats?.top_signal_type || "none yet"} tone="neutral" small />
        <StatTile
          label="Dead-lettered"
          value={stats ? stats.dead_letter_count.toString() : "—"}
          tone="muted"
        />
      </div>
    </div>
  );
}

function formatPct(x: number): string {
  return `${(x * 100).toFixed(0)}%`;
}

function StatTile({
  label,
  value,
  tone,
  small,
}: {
  label: string;
  value: string;
  tone: "neutral" | "warning" | "critical" | "muted";
  small?: boolean;
}) {
  return (
    <div className="stat-tile">
      <div className="stat-label">{label}</div>
      <div className={`stat-value tone-${tone} ${small ? "stat-value-small" : ""}`}>{value}</div>
    </div>
  );
}
