package geohash

import "testing"

// Classic reference value from the geohash spec (Wikipedia / geohash.org):
// lat=42.6, lng=-5.6 encodes to "ezs42" at precision 5.
func TestEncode_MatchesReferenceValue(t *testing.T) {
	got := Encode(42.6, -5.6, 5)
	want := "ezs42"
	if got != want {
		t.Errorf("Encode(42.6, -5.6, 5) = %q, want %q", got, want)
	}
}

func TestEncode_LengthMatchesPrecision(t *testing.T) {
	for _, precision := range []int{1, 4, 5, 9} {
		got := Encode(40.7128, -74.0060, precision)
		if len(got) != precision {
			t.Errorf("Encode(.., precision=%d) has length %d, want %d", precision, len(got), precision)
		}
	}
}

func TestSharesPrefix_NearbyPointsShareLongPrefix(t *testing.T) {
	// Two points ~100m apart in Manhattan.
	a := Encode(40.7128, -74.0060, 7)
	b := Encode(40.7129, -74.0061, 7)
	if !SharesPrefix(a, b, 5) {
		t.Errorf("expected nearby points %q, %q to share a 5-char prefix", a, b)
	}
}

func TestSharesPrefix_DistantPointsDoNotSharePrefix(t *testing.T) {
	// NYC vs Paris.
	nyc := Encode(40.7128, -74.0060, 4)
	paris := Encode(48.8566, 2.3522, 4)
	if SharesPrefix(nyc, paris, 4) {
		t.Errorf("expected NYC %q and Paris %q not to share a 4-char prefix", nyc, paris)
	}
}
