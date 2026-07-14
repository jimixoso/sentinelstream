import { useEffect, useRef, useState } from "react";
import { fetchAlerts, fetchLiveTransactions, radarWebSocketURL, type RadarEvent } from "./api";

export interface RadarPoint extends RadarEvent {
  receivedAt: number; // client-side ms timestamp, drives map fade/pulse animation
}

const MAX_POINTS = 400;
const MAX_ALERTS = 40;

export type ConnectionStatus = "connecting" | "open" | "closed";

// useRadarSocket owns the live WebSocket connection (GET /api/v1/radar/connect,
// prd_fraud_final.md §5) plus the two views the dashboard needs of the same
// event stream: recent points for the map, and flagged-only events for the
// alerts feed. On mount and on every reconnect it backfills from the REST
// endpoints (prd_fraud_final.md §6: "frontend auto-reconnects and calls
// GET /transactions/live to backfill on reconnect").
export function useRadarSocket() {
  const [points, setPoints] = useState<RadarPoint[]>([]);
  const [alerts, setAlerts] = useState<RadarPoint[]>([]);
  const [status, setStatus] = useState<ConnectionStatus>("connecting");
  const reconnectTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    let cancelled = false;
    let socket: WebSocket | null = null;

    async function backfill() {
      try {
        const [live, flagged] = await Promise.all([fetchLiveTransactions(), fetchAlerts()]);
        if (cancelled) return;
        const now = Date.now();
        setPoints(live.map((e) => ({ ...e, receivedAt: now })).reverse());
        setAlerts(flagged.map((e) => ({ ...e, receivedAt: now })));
      } catch {
        // Backend not reachable yet (e.g. still starting up) - the WebSocket
        // connect attempt below will keep retrying regardless.
      }
    }

    function connect() {
      if (cancelled) return;
      setStatus("connecting");
      socket = new WebSocket(radarWebSocketURL());

      socket.onopen = () => {
        if (cancelled) return;
        setStatus("open");
        backfill();
      };

      socket.onmessage = (msg) => {
        if (cancelled) return;
        const event: RadarEvent = JSON.parse(msg.data);
        const point: RadarPoint = { ...event, receivedAt: Date.now() };
        setPoints((prev) => [point, ...prev].slice(0, MAX_POINTS));
        if (event.type === "SWIPE_FLAGGED") {
          setAlerts((prev) => [point, ...prev].slice(0, MAX_ALERTS));
        }
      };

      socket.onclose = () => {
        if (cancelled) return;
        setStatus("closed");
        reconnectTimer.current = setTimeout(connect, 1500);
      };

      socket.onerror = () => {
        socket?.close();
      };
    }

    connect();

    return () => {
      cancelled = true;
      if (reconnectTimer.current) clearTimeout(reconnectTimer.current);
      socket?.close();
    };
  }, []);

  return { points, alerts, status };
}
