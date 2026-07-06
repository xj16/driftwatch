package drift

import (
	"strings"
	"testing"
)

func res(addr string, attrs map[string]string) Resource {
	parts := strings.SplitN(addr, ".", 2)
	r := Resource{Address: addr, Attributes: attrs}
	if len(parts) == 2 {
		r.Type, r.Name = parts[0], parts[1]
	}
	return r
}

func TestDiff(t *testing.T) {
	tests := []struct {
		name        string
		declared    []Resource
		observed    []Resource
		wantDrift   bool
		wantSummary string
		wantKinds   map[string]ChangeKind
	}{
		{
			name:        "identical no drift",
			declared:    []Resource{res("libvirt_domain.web", map[string]string{"vcpu": "2"})},
			observed:    []Resource{res("libvirt_domain.web", map[string]string{"vcpu": "2"})},
			wantDrift:   false,
			wantSummary: "0 added, 0 modified, 0 removed",
			wantKinds:   map[string]ChangeKind{"libvirt_domain.web": NoChange},
		},
		{
			name:        "added live only",
			declared:    []Resource{},
			observed:    []Resource{res("libvirt_domain.ghost", map[string]string{"vcpu": "1"})},
			wantDrift:   true,
			wantSummary: "1 added, 0 modified, 0 removed",
			wantKinds:   map[string]ChangeKind{"libvirt_domain.ghost": Added},
		},
		{
			name:        "removed declared only",
			declared:    []Resource{res("libvirt_domain.gone", map[string]string{"vcpu": "1"})},
			observed:    []Resource{},
			wantDrift:   true,
			wantSummary: "0 added, 0 modified, 1 removed",
			wantKinds:   map[string]ChangeKind{"libvirt_domain.gone": Removed},
		},
		{
			name:        "modified attribute",
			declared:    []Resource{res("libvirt_domain.web", map[string]string{"vcpu": "2", "memory": "1024"})},
			observed:    []Resource{res("libvirt_domain.web", map[string]string{"vcpu": "4", "memory": "1024"})},
			wantDrift:   true,
			wantSummary: "0 added, 1 modified, 0 removed",
			wantKinds:   map[string]ChangeKind{"libvirt_domain.web": Modified},
		},
		{
			name: "mixed drift",
			declared: []Resource{
				res("libvirt_domain.web", map[string]string{"vcpu": "2"}),
				res("libvirt_domain.db", map[string]string{"vcpu": "1"}),
			},
			observed: []Resource{
				res("libvirt_domain.web", map[string]string{"vcpu": "8"}),
				res("libvirt_domain.cache", map[string]string{"vcpu": "1"}),
			},
			wantDrift:   true,
			wantSummary: "1 added, 1 modified, 1 removed",
			wantKinds: map[string]ChangeKind{
				"libvirt_domain.web":   Modified,
				"libvirt_domain.db":    Removed,
				"libvirt_domain.cache": Added,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rep := Diff(tt.declared, tt.observed)

			if got := rep.HasDrift(); got != tt.wantDrift {
				t.Errorf("HasDrift() = %v, want %v", got, tt.wantDrift)
			}
			if got := rep.Summary(); got != tt.wantSummary {
				t.Errorf("Summary() = %q, want %q", got, tt.wantSummary)
			}
			gotKinds := map[string]ChangeKind{}
			for _, d := range rep.Diffs {
				gotKinds[d.Address] = d.Kind
			}
			for addr, want := range tt.wantKinds {
				if gotKinds[addr] != want {
					t.Errorf("kind[%s] = %v, want %v", addr, gotKinds[addr], want)
				}
			}
		})
	}
}

func TestModifiedAttributeDiff(t *testing.T) {
	declared := []Resource{res("x.y", map[string]string{"a": "1", "onlydeclared": "d"})}
	observed := []Resource{res("x.y", map[string]string{"a": "2", "onlyobserved": "o"})}

	rep := Diff(declared, observed)
	changed := rep.Changed()
	if len(changed) != 1 {
		t.Fatalf("want 1 changed resource, got %d", len(changed))
	}
	got := map[string]AttributeDiff{}
	for _, a := range changed[0].Attributes {
		got[a.Key] = a
	}

	if d := got["a"]; d.Declared != "1" || d.Observed != "2" {
		t.Errorf("attr a = %+v, want declared=1 observed=2", d)
	}
	if d := got["onlydeclared"]; d.Declared != "d" || d.Observed != "" {
		t.Errorf("attr onlydeclared = %+v, want declared=d observed=empty", d)
	}
	if d := got["onlyobserved"]; d.Declared != "" || d.Observed != "o" {
		t.Errorf("attr onlyobserved = %+v, want declared=empty observed=o", d)
	}
}

func TestUnifiedDiffDeterministic(t *testing.T) {
	declared := []Resource{
		res("z.last", map[string]string{"k": "1"}),
		res("a.first", map[string]string{"k": "1"}),
	}
	observed := []Resource{}

	rep := Diff(declared, observed)
	out1 := rep.UnifiedDiff()
	out2 := rep.UnifiedDiff()
	if out1 != out2 {
		t.Errorf("UnifiedDiff not deterministic:\n%q\n%q", out1, out2)
	}
	// a.first must appear before z.last (sorted by address).
	if strings.Index(out1, "a.first") > strings.Index(out1, "z.last") {
		t.Errorf("UnifiedDiff not sorted by address:\n%s", out1)
	}
}

func TestChangeKindString(t *testing.T) {
	cases := map[ChangeKind]string{
		NoChange: "no-change",
		Added:    "added",
		Removed:  "removed",
		Modified: "modified",
	}
	for k, want := range cases {
		if got := k.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", k, got, want)
		}
	}
}
