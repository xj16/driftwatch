package drift

import (
	"strings"
	"testing"
)

func TestPatchModifiedIsValidUnifiedDiff(t *testing.T) {
	declared := []Resource{res("libvirt_domain.web", map[string]string{"vcpu": "2", "memory": "2048"})}
	observed := []Resource{res("libvirt_domain.web", map[string]string{"vcpu": "4", "memory": "2048"})}

	patch := Diff(declared, observed).Patch()

	// A real unified diff has ---/+++ file headers and an @@ hunk header.
	for _, want := range []string{
		"--- a/libvirt_domain.web",
		"+++ b/libvirt_domain.web",
		"@@ ",
		`-vcpu = "2"`,
		`+vcpu = "4"`,
	} {
		if !strings.Contains(patch, want) {
			t.Errorf("patch missing %q:\n%s", want, patch)
		}
	}
	// The differ only surfaces changed attributes, so the unchanged memory must
	// not appear on either side of the diff.
	if strings.Contains(patch, "memory") {
		t.Errorf("unchanged memory should not appear in the diff:\n%s", patch)
	}
}

func TestPatchAddedRemoved(t *testing.T) {
	declared := []Resource{res("libvirt_network.gone", map[string]string{"mode": "nat"})}
	observed := []Resource{res("libvirt_domain.ghost", map[string]string{"vcpu": "1"})}

	patch := Diff(declared, observed).Patch()
	if !strings.Contains(patch, "--- a/libvirt_domain.ghost") {
		t.Errorf("expected added resource file header:\n%s", patch)
	}
	if !strings.Contains(patch, "--- a/libvirt_network.gone") {
		t.Errorf("expected removed resource file header:\n%s", patch)
	}
}

func TestPatchDeterministic(t *testing.T) {
	declared := []Resource{
		res("z.last", map[string]string{"k": "1"}),
		res("a.first", map[string]string{"k": "2"}),
	}
	observed := []Resource{
		res("z.last", map[string]string{"k": "9"}),
		res("a.first", map[string]string{"k": "8"}),
	}
	rep := Diff(declared, observed)
	if rep.Patch() != rep.Patch() {
		t.Error("Patch not deterministic")
	}
	// a.first before z.last
	p := rep.Patch()
	if strings.Index(p, "a.first") > strings.Index(p, "z.last") {
		t.Errorf("patch not sorted by address:\n%s", p)
	}
}

func TestFingerprintStableAndSensitive(t *testing.T) {
	base := Diff(
		[]Resource{res("x.y", map[string]string{"a": "1"})},
		[]Resource{res("x.y", map[string]string{"a": "2"})},
	)
	same := Diff(
		[]Resource{res("x.y", map[string]string{"a": "1"})},
		[]Resource{res("x.y", map[string]string{"a": "2"})},
	)
	if base.Fingerprint() != same.Fingerprint() {
		t.Error("identical drift produced different fingerprints")
	}
	if base.Fingerprint() == "" || len(base.Fingerprint()) != 12 {
		t.Errorf("unexpected fingerprint %q", base.Fingerprint())
	}

	different := Diff(
		[]Resource{res("x.y", map[string]string{"a": "1"})},
		[]Resource{res("x.y", map[string]string{"a": "3"})},
	)
	if base.Fingerprint() == different.Fingerprint() {
		t.Error("different drift produced identical fingerprints")
	}
}

func TestNormalizationKillsFalsePositives(t *testing.T) {
	// Declared as Terraform-style native types (stringified), observed as
	// provider-style strings that mean the same thing.
	declared := []Resource{res("libvirt_domain.web", map[string]string{
		"vcpu":    "2",
		"running": "true",
		"memory":  "2048",
	})}
	observed := []Resource{res("libvirt_domain.web", map[string]string{
		"vcpu":    "2.0",    // float spelling
		"running": "yes",    // boolean spelling
		"memory":  `"2048"`, // quoted
	})}
	rep := Diff(declared, observed)
	if rep.HasDrift() {
		t.Errorf("expected no drift after normalization, got: %s", rep.UnifiedDiff())
	}
}
