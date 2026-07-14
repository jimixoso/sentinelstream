import { useState } from "react";
import { triggerStrike, type StrikePattern } from "../api";

// The live-demo trigger (prd_fraud_final.md §7): "hit Simulate BIN Attack...
// a cluster of pulsing red transactions erupts... within seconds."
export function ControlPanel() {
  const [pending, setPending] = useState<StrikePattern | null>(null);
  const [lastResult, setLastResult] = useState<string | null>(null);

  async function fire(pattern: StrikePattern) {
    setPending(pattern);
    setLastResult(null);
    try {
      await triggerStrike(pattern);
      setLastResult(`${labelFor(pattern)} triggered`);
    } catch {
      setLastResult("Strike failed - is the ingest service running?");
    } finally {
      setPending(null);
    }
  }

  return (
    <div className="panel control-panel">
      <div className="panel-header">Simulate attack</div>
      <button
        className="strike-button strike-critical"
        disabled={pending !== null}
        onClick={() => fire("bin_attack")}
      >
        {pending === "bin_attack" ? "Firing…" : "Simulate BIN Attack"}
      </button>
      <button
        className="strike-button strike-warning"
        disabled={pending !== null}
        onClick={() => fire("impossible_travel")}
      >
        {pending === "impossible_travel" ? "Firing…" : "Simulate Impossible Travel"}
      </button>
      {lastResult && <div className="strike-result">{lastResult}</div>}
    </div>
  );
}

function labelFor(pattern: StrikePattern): string {
  return pattern === "bin_attack" ? "BIN attack" : "Impossible travel";
}
