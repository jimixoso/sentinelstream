import { useEffect, useRef, useState } from "react";
import DeckGL from "@deck.gl/react";
import { ScatterplotLayer } from "@deck.gl/layers";
import { Map } from "react-map-gl/maplibre";
import "maplibre-gl/dist/maplibre-gl.css";
import type { RadarPoint } from "../useRadarSocket";

// CARTO's free, no-token dark basemap - matches the operations-center dark
// theme (dataviz skill: dark chart surface #1a1a19) without needing a
// Mapbox API key for a project that never touches real user data anyway.
const MAP_STYLE = "https://basemaps.cartocdn.com/gl/dark-matter-gl-style/style.json";

const INITIAL_VIEW_STATE = {
  longitude: -30,
  latitude: 35,
  zoom: 1.6,
  pitch: 0,
  bearing: 0,
};

// Status colors from the dataviz skill's fixed status palette (never
// themed): good #0ca30c, critical #d03b3b, as RGB triples for deck.gl.
const GOOD_RGB: [number, number, number] = [12, 163, 12];
const CRITICAL_RGB: [number, number, number] = [208, 59, 59];

const FADE_MS = 6000; // normal dots fade out over 6s
const PULSE_MS = 1400; // flagged ripple expands over 1.4s then holds
const PRUNE_AFTER_MS = 8000;

export function RadarMap({ points }: { points: RadarPoint[] }) {
  const [now, setNow] = useState(() => Date.now());
  const rafRef = useRef<number | undefined>(undefined);

  useEffect(() => {
    const tick = () => {
      setNow(Date.now());
      rafRef.current = requestAnimationFrame(tick);
    };
    rafRef.current = requestAnimationFrame(tick);
    return () => {
      if (rafRef.current) cancelAnimationFrame(rafRef.current);
    };
  }, []);

  const visible = points.filter((p) => now - p.receivedAt < PRUNE_AFTER_MS);

  const layer = new ScatterplotLayer<RadarPoint>({
    id: "radar-points",
    data: visible,
    getPosition: (p) => [p.geo_lng, p.geo_lat],
    getFillColor: (p) => {
      const age = now - p.receivedAt;
      const flagged = p.type === "SWIPE_FLAGGED";
      const base = flagged ? CRITICAL_RGB : GOOD_RGB;
      const alpha = flagged
        ? 255 // flagged points stay fully opaque until pruned - they're the point
        : Math.max(30, 255 - (age / FADE_MS) * 255);
      return [base[0], base[1], base[2], alpha];
    },
    getRadius: (p) => {
      const age = now - p.receivedAt;
      if (p.type === "SWIPE_FLAGGED") {
        const t = Math.min(age / PULSE_MS, 1);
        // ease-out expanding ripple, then a smaller steady dot underneath
        return 16 * t + 6;
      }
      return 5;
    },
    // Pixel space, not meters: at the near-global INITIAL_VIEW_STATE zoom
    // (1.6), a meter-sized radius (even thousands of meters) is sub-pixel
    // and invisible. Pixel units keep dots a constant, visible screen size
    // regardless of zoom - what a "radar" map actually wants.
    radiusUnits: "pixels",
    radiusMinPixels: 3,
    stroked: true,
    getLineColor: [255, 255, 255, 90],
    lineWidthMinPixels: 1,
    updateTriggers: {
      getFillColor: now,
      getRadius: now,
    },
    pickable: true,
  });

  return (
    <DeckGL
      initialViewState={INITIAL_VIEW_STATE}
      controller={true}
      layers={[layer]}
      getTooltip={({ object }: { object?: RadarPoint }) =>
        object
          ? {
              html: `<div class="radar-tooltip">
            <strong>${object.type === "SWIPE_FLAGGED" ? "FLAGGED" : "OK"}</strong> · ${object.decision}<br/>
            ${(object.amount_cents / 100).toFixed(2)} USD · ${object.merchant_id}
            ${object.reasons?.length ? `<br/>${object.reasons.join(", ")}` : ""}
          </div>`,
            }
          : null
      }
    >
      <Map mapStyle={MAP_STYLE} reuseMaps />
    </DeckGL>
  );
}
