package ingest

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"
)

// StrikeRequest is POST /api/v1/sim/strike's body (prd_fraud_final.md §5):
// the live-demo trigger for a simulated attack pattern.
type StrikeRequest struct {
	Pattern      string    `json:"pattern"` // "bin_attack" | "impossible_travel"
	CardHash     string    `json:"card_hash,omitempty"`
	MerchantID   string    `json:"merchant_id,omitempty"`
	CoordsA      []float64 `json:"coords_a,omitempty"` // [lat, lng]
	CoordsB      []float64 `json:"coords_b,omitempty"` // [lat, lng]
	SecondsApart int       `json:"seconds_apart,omitempty"`
	Count        int       `json:"count,omitempty"` // bin_attack only
}

const (
	defaultStrikeCount     = 8
	maxStrikeCount         = 50
	defaultStrikeMerchant  = "merch-grocery-nyc"
	defaultSecondsApart    = 4
	defaultStrikeAmountBin = 5000 // $50, a plausible card-testing amount
	defaultStrikeAmountTvl = 2000
)

// StrikeHandler implements POST /api/v1/sim/strike. It injects synthetic
// events through the same StreamWriter seam as Handler - the demo trigger
// is not a separate code path from real ingestion, it's just events an
// operator asked for instead of the generator.
//
// Assumption (prd_fraud_final.md §10, 2026-07-13): velocity_spike is a
// per-card_hash signal (CardStateProfile is keyed by card_hash, not
// merchant_id - see scorer/profile_store.go). A literal "BIN attack" tests
// many distinct stolen card numbers against one merchant, which would
// never trip a per-card signal. To make the documented demo narrative
// ("hit Simulate BIN Attack... alerts feed fills with velocity_spike
// reasons") actually work against the signals as implemented, bin_attack
// replays one card rapidly instead of many distinct ones - a rapid-testing
// pattern on a single compromised card, which is still an explainable,
// real fraud pattern. Revisit only if a genuinely per-merchant velocity
// signal is added (that would be a new signal, gated by GOVERNANCE.md's
// approval list, not a change to this one).
type StrikeHandler struct {
	Writer StreamWriter
	Stream string
}

func (h *StrikeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req StrikeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "malformed JSON body", http.StatusBadRequest)
		return
	}

	var swipes []Swipe
	switch req.Pattern {
	case "bin_attack":
		swipes = buildBinAttack(req)
	case "impossible_travel":
		var err error
		swipes, err = buildImpossibleTravel(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	default:
		http.Error(w, `pattern must be "bin_attack" or "impossible_travel"`, http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	for _, s := range swipes {
		if err := h.Writer.Add(ctx, h.Stream, s); err != nil {
			log.Printf("sim/strike: XADD %s failed: %v", h.Stream, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(map[string]interface{}{ //nolint:errcheck
		"pattern":         req.Pattern,
		"events_injected": len(swipes),
	})
}

func buildBinAttack(req StrikeRequest) []Swipe {
	cardHash := req.CardHash
	if cardHash == "" {
		cardHash = fmt.Sprintf("strike-card-%d", time.Now().UnixNano())
	}
	merchantID := req.MerchantID
	if merchantID == "" {
		merchantID = defaultStrikeMerchant
	}
	count := req.Count
	if count <= 0 {
		count = defaultStrikeCount
	}
	if count > maxStrikeCount {
		count = maxStrikeCount
	}

	base := time.Now().UnixMilli()
	swipes := make([]Swipe, 0, count)
	for i := 0; i < count; i++ {
		swipes = append(swipes, Swipe{
			EventID:     fmt.Sprintf("strike-bin-%d-%d", base, i),
			CardHash:    cardHash,
			MerchantID:  merchantID,
			AmountCents: defaultStrikeAmountBin,
			GeoLat:      40.7128,
			GeoLng:      -74.0060,
			Channel:     "card_not_present",
			Timestamp:   base + int64(i)*200,
		})
	}
	return swipes
}

func buildImpossibleTravel(req StrikeRequest) ([]Swipe, error) {
	coordsA, coordsB := req.CoordsA, req.CoordsB
	if len(coordsA) == 0 && len(coordsB) == 0 {
		coordsA = []float64{40.7128, -74.0060} // NYC
		coordsB = []float64{48.8566, 2.3522}   // Paris
	}
	if len(coordsA) != 2 || len(coordsB) != 2 {
		return nil, fmt.Errorf("coords_a and coords_b must each be [lat, lng]")
	}

	cardHash := req.CardHash
	if cardHash == "" {
		cardHash = fmt.Sprintf("strike-card-%d", time.Now().UnixNano())
	}
	merchantID := req.MerchantID
	if merchantID == "" {
		merchantID = defaultStrikeMerchant
	}
	secondsApart := req.SecondsApart
	if secondsApart <= 0 {
		secondsApart = defaultSecondsApart
	}

	base := time.Now().UnixMilli()
	return []Swipe{
		{
			EventID:     fmt.Sprintf("strike-travel-%d-a", base),
			CardHash:    cardHash,
			MerchantID:  merchantID,
			AmountCents: defaultStrikeAmountTvl,
			GeoLat:      coordsA[0],
			GeoLng:      coordsA[1],
			Channel:     "card_present",
			Timestamp:   base,
		},
		{
			EventID:     fmt.Sprintf("strike-travel-%d-b", base),
			CardHash:    cardHash,
			MerchantID:  merchantID,
			AmountCents: defaultStrikeAmountTvl,
			GeoLat:      coordsB[0],
			GeoLng:      coordsB[1],
			Channel:     "card_present",
			Timestamp:   base + int64(secondsApart)*1000,
		},
	}, nil
}
