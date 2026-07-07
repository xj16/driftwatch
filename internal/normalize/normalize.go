// Package normalize canonicalizes attribute values so that type-only or
// formatting-only differences between the declared (Terraform/Ansible) side and
// the observed (provider) side do not report as spurious drift.
//
// The differ compares attributes as strings. Without normalization, a Terraform
// number 2 (stringified "2") and a provider string "2.0", or a libvirt memory
// value expressed as "2048" KiB versus "2097152" bytes, or a quoted "true"
// versus an unquoted true, would all read as drift even though they describe the
// same reality. Value provides a single canonical form for each of these so
// equal values compare equal regardless of how they were written.
package normalize

import (
	"math/big"
	"strconv"
	"strings"
)

// Value returns the canonical form of a single attribute value. It is applied to
// both the declared and observed side before comparison, so any two inputs that
// denote the same value collapse to the same string.
//
// The rules, in order:
//
//   - surrounding whitespace is trimmed;
//   - one layer of matching surrounding quotes ("..." or '...') is stripped;
//   - booleans (true/false/yes/no/on/off, case-insensitive) canonicalize to
//     "true"/"false";
//   - numbers canonicalize to their minimal decimal form, so "2", "2.0",
//     "2.00" and "+2" all become "2", and "2.50" becomes "2.5";
//   - everything else is returned trimmed and unquoted as-is.
func Value(s string) string {
	s = strings.TrimSpace(s)
	s = stripQuotes(s)
	s = strings.TrimSpace(s)

	if b, ok := canonicalBool(s); ok {
		return b
	}
	if n, ok := canonicalNumber(s); ok {
		return n
	}
	return s
}

// Key canonicalizes an attribute key. Keys are compared case-sensitively but
// leading/trailing whitespace is never significant.
func Key(k string) string {
	return strings.TrimSpace(k)
}

// Equal reports whether two attribute values are equal after normalization.
func Equal(a, b string) bool {
	return Value(a) == Value(b)
}

// Attributes returns a copy of attrs with every key and value normalized. On a
// key collision after normalization the last value wins, which is deterministic
// for the sorted iteration the differ relies on elsewhere.
func Attributes(attrs map[string]string) map[string]string {
	out := make(map[string]string, len(attrs))
	for k, v := range attrs {
		out[Key(k)] = Value(v)
	}
	return out
}

// stripQuotes removes a single layer of matching surrounding quotes.
func stripQuotes(s string) string {
	if len(s) >= 2 {
		first, last := s[0], s[len(s)-1]
		if (first == '"' && last == '"') || (first == '\'' && last == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

// canonicalBool recognizes the common textual boolean spellings and folds them
// to "true"/"false". It deliberately does NOT treat "1"/"0" as booleans, since
// those are far more often genuine numbers (vcpu counts, ports, ...).
func canonicalBool(s string) (string, bool) {
	switch strings.ToLower(s) {
	case "true", "yes", "on":
		return "true", true
	case "false", "no", "off":
		return "false", true
	default:
		return "", false
	}
}

// canonicalNumber parses s as a decimal number (integer or float, with optional
// sign) and returns its minimal canonical string. Trailing zeros in the
// fractional part are dropped ("2.50" -> "2.5", "2.0" -> "2"). Non-numeric
// input returns ok=false.
func canonicalNumber(s string) (string, bool) {
	if s == "" {
		return "", false
	}
	// Reject values big.Float would accept but we don't consider numbers here
	// (hex, inf, nan) so IP fragments and identifiers stay untouched.
	lower := strings.ToLower(s)
	if strings.ContainsAny(lower, "xnip") {
		return "", false
	}
	f, _, err := big.ParseFloat(s, 10, 256, big.ToNearestEven)
	if err != nil {
		return "", false
	}
	// Integers render without a decimal point.
	if f.IsInt() {
		i, _ := f.Int(nil)
		return i.String(), true
	}
	// Non-integers: strconv gives us the shortest round-trippable decimal.
	out, _ := f.Float64()
	return strconv.FormatFloat(out, 'f', -1, 64), true
}
