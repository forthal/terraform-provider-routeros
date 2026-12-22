package routeros

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

var bitUnitMap = map[byte]uint64{
	// RouterOS takes kilo in either case (max-limit=30k is stored as 30000), but
	// only upper case for the larger units: 30m is an "invalid trailing char"
	// error, 30M is 30000000.
	'k': 1e3,
	'K': 1e3,
	'M': 1e6,
	'G': 1e9,
	'T': 1e12,
	'P': 1e15,
	'E': 1e18,
}

// reBitValue is a rate: a whole number, or the digits in front of a point, those
// behind it and the unit. RouterOS takes a space or a plus in front of the first
// only.
var reBitValue = regexp.MustCompile(`^(?: *\+?(0x[0-9a-fA-F]*|\d+)|(0x[0-9a-fA-F]*|\d*)(?:\.([0-9a-fA-F]+))?([kKMGTPE]?))$`)

// ParseBitValues reads a rate as RouterOS does: 1.5M, 0x10, +10, and 1.9 as 1. A
// leading zero is octal with a unit or a fraction only (010k is 8000, 010 is 10).
func ParseBitValues(s string) (uint64, error) {
	n, err := parseBits(s)
	if err != nil {
		return 0, err
	}
	// RouterOS does not check for an overflow of a number with a unit.
	return n.And(n, new(big.Int).SetUint64(math.MaxUint64)).Uint64(), nil
}

// parseBits is ParseBitValues with the number before RouterOS cuts it to 64 bits.
func parseBits(s string) (*big.Int, error) {
	invalid := fmt.Errorf(`bits: invalid value %q`, s)
	if s == "-0" {
		return new(big.Int), nil
	}
	// Cut 'bps'.
	if l := len(s); l > 4 && s[l-3:] == "bps" {
		s = s[:l-3]
	}
	m := reBitValue.FindStringSubmatch(s)
	if m == nil || m[1]+m[2]+m[3] == "" {
		return nil, invalid
	}
	whole, fraction, base := m[1], "", 10
	if whole == "" {
		whole, fraction = m[2], m[3]
		if len(whole) > 1 && whole[0] == '0' {
			base = 8
		}
	}
	if strings.HasPrefix(whole, "0x") {
		whole, base = whole[2:], 16
	}
	unit := uint64(1)
	if m[4] != "" {
		unit = bitUnitMap[m[4][0]]
	}
	// (whole + fraction/scale) * unit, cut down to a whole number.
	n, ok := new(big.Int).SetString("0"+whole+fraction, base)
	if !ok {
		return nil, invalid
	}
	scale := new(big.Int).Exp(big.NewInt(int64(base)), big.NewInt(int64(len(fraction))), nil)
	n.Mul(n, new(big.Int).SetUint64(unit)).Quo(n, scale)
	if unit == 1 && !n.IsUint64() {
		return nil, invalid
	}
	return n, nil
}

// ValidationRate is for a rate of a queue: it refuses what RouterOS refuses, and
// a number that it stores as another one (-1, or one above 9223372036854775807).
func ValidationRate(i interface{}, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
	}
	if v == "" {
		return nil, nil
	}
	n, err := parseBits(v)
	if err != nil || !n.IsInt64() || strings.HasSuffix(v, "bps") || reExa.MatchString(v) {
		return nil, []error{fmt.Errorf("expected %s to be a number from 0 to %d, with k, M, G, T or P behind it or without, "+
			"got %q", k, uint64(math.MaxInt64), v)}
	}
	return nil, nil
}

// reExa is a rate with the unit E, which RouterOS does not know; in 0x1E it is a digit.
var reExa = regexp.MustCompile(`^[0-9.]+E$`)

var byteUnitMap = map[byte]uint64{
	'K': 1 << 10,
	'M': 1 << 20,
	'G': 1 << 30,
	'T': 1 << 40,
	'P': 1 << 50,
	'E': 1 << 60,
}

func ParseByteValues(s string) (uint64, error) {
	var unit uint64 = 1

	// Special case: if all that is left is "0", this is zero.
	if s == "0" {
		return 0, nil
	}
	if s == "" {
		return 0, fmt.Errorf(`bytes: invalid value %q`, s)
	}

	// Cut 'Bps'.
	// if l := len(s); l > 4 && s[l-3:] == "Bps" {
	// 	s = s[:l-3]
	// }

	// Verifying the value.
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			// The last symbol.
			if i == len(s)-1 {
				var ok bool
				unit, ok = byteUnitMap[s[i]]
				if !ok {
					return 0, fmt.Errorf(`bytes: unknown unit %q in value %q`, string(s[i]), s)
				}
				s = s[:i]
			} else {
				return 0, fmt.Errorf(`bytes: invalid value %q`, s)
			}
		}
	}

	d, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf(`bytes: invalid value %q`, s)
	}

	// We do not control overflow on multiplication!
	return d * unit, nil
}
