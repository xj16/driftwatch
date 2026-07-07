package normalize

import (
	"math/big"
	"strings"
)

// unitBytes maps common memory-unit suffixes (libvirt/Terraform spellings) to
// their size in bytes. libvirt XML uses KiB/MiB/GiB style powers-of-two units
// (and, confusingly, "KB"/"MB"/"GB" as aliases for the binary units), while
// Terraform's libvirt provider declares plain MiB integers.
var unitBytes = map[string]int64{
	"b":     1,
	"bytes": 1,
	"kib":   1 << 10,
	"kb":    1 << 10, // libvirt treats KB as binary
	"k":     1 << 10,
	"mib":   1 << 20,
	"mb":    1 << 20,
	"m":     1 << 20,
	"gib":   1 << 30,
	"gb":    1 << 30,
	"g":     1 << 30,
	"tib":   1 << 40,
	"tb":    1 << 40,
	"t":     1 << 40,
}

// MemoryMiB converts a memory quantity to a canonical whole-number-of-MiB
// string, so that "2048" (already MiB), "2097152 KiB", "2 GiB" and "2048MiB"
// all canonicalize to "2048". The input may carry an inline unit suffix; when
// none is present the value is interpreted using the supplied defaultUnit
// (e.g. "KiB" for a raw libvirt memory value, "MiB" for a Terraform one).
//
// A non-numeric or non-integer-MiB result returns ("", false) so callers can
// fall back to the raw value rather than lose information.
func MemoryMiB(s, defaultUnit string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}

	num, unit := splitNumberUnit(s)
	if unit == "" {
		unit = defaultUnit
	}
	factor, ok := unitBytes[strings.ToLower(strings.TrimSpace(unit))]
	if !ok {
		return "", false
	}

	f, _, err := big.ParseFloat(num, 10, 256, big.ToNearestEven)
	if err != nil {
		return "", false
	}
	// bytes = num * factor
	f.Mul(f, big.NewFloat(float64(factor)))
	// mib = bytes / 2^20
	f.Quo(f, big.NewFloat(float64(1<<20)))
	if !f.IsInt() {
		return "", false
	}
	i, _ := f.Int(nil)
	return i.String(), true
}

// splitNumberUnit separates a leading numeric prefix from a trailing unit
// suffix, e.g. "2048 MiB" -> ("2048", "MiB"), "2097152" -> ("2097152", "").
func splitNumberUnit(s string) (num, unit string) {
	i := 0
	for i < len(s) {
		c := s[i]
		if (c >= '0' && c <= '9') || c == '.' || c == '+' || c == '-' {
			i++
			continue
		}
		break
	}
	return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i:])
}
