package normalize

import "testing"

func TestValue(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		// whitespace
		{"trims spaces", "  hello  ", "hello"},
		{"trims tabs", "\tx\t", "x"},

		// quotes
		{"strips double quotes", `"nginx"`, "nginx"},
		{"strips single quotes", `'nginx'`, "nginx"},
		{"keeps mismatched quotes", `"nginx'`, `"nginx'`},
		{"strips then trims", `  "  spaced  "  `, "spaced"},

		// numeric equivalence — the headline false-positive killer
		{"int stays int", "2", "2"},
		{"trailing zero float", "2.0", "2"},
		{"two trailing zeros", "2.00", "2"},
		{"plus sign", "+2", "2"},
		{"negative", "-3", "-3"},
		{"fractional trailing zero", "2.50", "2.5"},
		{"quoted number", `"2.0"`, "2"},
		{"big int", "2097152", "2097152"},
		{"leading zeros", "007", "7"},

		// booleans
		{"true", "true", "true"},
		{"True uppercase", "True", "true"},
		{"yes", "yes", "true"},
		{"on", "ON", "true"},
		{"false", "false", "false"},
		{"no", "No", "false"},
		{"off", "off", "false"},
		{"quoted bool", `"true"`, "true"},

		// things that must NOT be mangled
		{"1 stays numeric not bool", "1", "1"},
		{"0 stays numeric not bool", "0", "0"},
		{"ip address untouched", "10.10.0.0/24", "10.10.0.0/24"},
		{"identifier untouched", "nat", "nat"},
		{"path untouched", "/etc/driftwatch", "/etc/driftwatch"},
		{"hostname untouched", "web-server", "web-server"},
		{"empty stays empty", "", ""},
		{"hex not treated as number", "0xff", "0xff"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Value(tt.in); got != tt.want {
				t.Errorf("Value(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestEqual(t *testing.T) {
	equal := [][2]string{
		{"2", "2.0"},
		{"2", `"2"`},
		{"true", "yes"},
		{"false", "OFF"},
		{"  x  ", "x"},
		{"2.50", "2.5"},
	}
	for _, pair := range equal {
		if !Equal(pair[0], pair[1]) {
			t.Errorf("Equal(%q, %q) = false, want true", pair[0], pair[1])
		}
	}
	notEqual := [][2]string{
		{"2", "3"},
		{"true", "false"},
		{"nginx", "apache"},
		{"1", "true"}, // 1 is a number, not a boolean
	}
	for _, pair := range notEqual {
		if Equal(pair[0], pair[1]) {
			t.Errorf("Equal(%q, %q) = true, want false", pair[0], pair[1])
		}
	}
}

func TestAttributes(t *testing.T) {
	in := map[string]string{
		"  vcpu ": "2.0",
		"running": `"true"`,
		"name":    " web ",
	}
	got := Attributes(in)
	want := map[string]string{
		"vcpu":    "2",
		"running": "true",
		"name":    "web",
	}
	if len(got) != len(want) {
		t.Fatalf("Attributes len = %d, want %d: %v", len(got), len(want), got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("Attributes[%q] = %q, want %q", k, got[k], v)
		}
	}
}

func TestMemoryMiB(t *testing.T) {
	tests := []struct {
		name        string
		in          string
		defaultUnit string
		want        string
		ok          bool
	}{
		{"plain mib default", "2048", "MiB", "2048", true},
		{"kib to mib", "2097152", "KiB", "2048", true},
		{"bytes to mib", "2147483648", "B", "2048", true},
		{"inline gib", "2 GiB", "MiB", "2048", true},
		{"inline mib suffix", "2048MiB", "KiB", "2048", true},
		{"libvirt KB is binary", "2097152", "KB", "2048", true},
		{"non-integer mib fails", "1536", "KiB", "", false}, // 1536 KiB = 1.5 MiB
		{"garbage fails", "lots", "MiB", "", false},
		{"empty fails", "", "MiB", "", false},
		{"unknown unit fails", "10", "furlongs", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := MemoryMiB(tt.in, tt.defaultUnit)
			if ok != tt.ok {
				t.Fatalf("MemoryMiB(%q,%q) ok = %v, want %v", tt.in, tt.defaultUnit, ok, tt.ok)
			}
			if got != tt.want {
				t.Errorf("MemoryMiB(%q,%q) = %q, want %q", tt.in, tt.defaultUnit, got, tt.want)
			}
		})
	}
}
