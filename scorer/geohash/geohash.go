// Package geohash implements standard base32 geohash encoding
// (https://en.wikipedia.org/wiki/Geohash). It exists so the scorer's
// impossible_travel signal can compare locations by shared prefix instead
// of computing Haversine distance on every event (prd_fraud_final.md §6).
package geohash

const base32Alphabet = "0123456789bcdefghjkmnpqrstuvwxyz"

// Encode returns the base32 geohash for (lat, lng) at the given character
// precision, using the standard bit-interleaving algorithm: each output
// character encodes 5 bits, alternating which half of the remaining
// lat/lng range each bit narrows down, starting with longitude.
func Encode(lat, lng float64, precision int) string {
	latRange := [2]float64{-90, 90}
	lngRange := [2]float64{-180, 180}

	out := make([]byte, precision)
	bit, ch, isEven := 0, 0, true

	for i := 0; i < precision; {
		if isEven {
			mid := (lngRange[0] + lngRange[1]) / 2
			if lng >= mid {
				ch = ch<<1 | 1
				lngRange[0] = mid
			} else {
				ch = ch << 1
				lngRange[1] = mid
			}
		} else {
			mid := (latRange[0] + latRange[1]) / 2
			if lat >= mid {
				ch = ch<<1 | 1
				latRange[0] = mid
			} else {
				ch = ch << 1
				latRange[1] = mid
			}
		}
		isEven = !isEven

		if bit < 4 {
			bit++
		} else {
			out[i] = base32Alphabet[ch]
			i++
			bit, ch = 0, 0
		}
	}
	return string(out)
}

// SharesPrefix reports whether a and b agree on their first n characters.
// Callers use this as the "close enough" test for impossible-travel
// checks: two geohashes sharing a long prefix are geographically close,
// without needing to decode either back into coordinates.
func SharesPrefix(a, b string, n int) bool {
	if len(a) < n || len(b) < n {
		return false
	}
	return a[:n] == b[:n]
}
