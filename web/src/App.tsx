import { StatsBar } from "./components/StatsBar";
import { RadarMap } from "./components/RadarMap";
import { AlertsFeed } from "./components/AlertsFeed";
import { ControlPanel } from "./components/ControlPanel";
import { useRadarSocket } from "./useRadarSocket";

function App() {
  const { points, alerts, status } = useRadarSocket();

  return (
    <div className="app-shell">
      <StatsBar status={status} />
      <div className="main-area">
        <div className="map-area">
          <RadarMap points={points} />
          <div className="map-legend">
            <div className="legend-item">
              <span className="legend-swatch good" />
              Approved
            </div>
            <div className="legend-item">
              <span className="legend-swatch critical" />
              Flagged (review / block)
            </div>
          </div>
        </div>
        <div className="side-rail">
          <ControlPanel />
          <AlertsFeed alerts={alerts} />
        </div>
      </div>
    </div>
  );
}

export default App;
