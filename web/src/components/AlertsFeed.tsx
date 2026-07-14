import type { RadarPoint } from "../useRadarSocket";

export function AlertsFeed({ alerts }: { alerts: RadarPoint[] }) {
  return (
    <div className="panel alerts-feed">
      <div className="panel-header">
        Fraud alerts
        <span className="panel-count">{alerts.length}</span>
      </div>
      {alerts.length === 0 ? (
        <div className="empty-state">No flagged transactions yet.</div>
      ) : (
        <ul className="alerts-list">
          {alerts.map((a) => (
            <li key={a.event_id} className={`alert-row decision-${a.decision}`}>
              <div className="alert-row-top">
                <span className={`decision-badge decision-${a.decision}`}>{a.decision}</span>
                <span className="alert-amount">${(a.amount_cents / 100).toFixed(2)}</span>
              </div>
              <div className="alert-merchant">{a.merchant_id}</div>
              <div className="alert-reasons">{a.reasons?.join(", ")}</div>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
