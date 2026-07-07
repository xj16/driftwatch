package reconcile

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/xj16/driftwatch/internal/drift"
	"github.com/xj16/driftwatch/internal/parse"
	"github.com/xj16/driftwatch/internal/provider"
)

// updateGolden regenerates the golden files instead of asserting against them.
// Run: go test ./internal/reconcile -run TestGolden -update
var updateGolden = flag.Bool("update", false, "update golden files")

// exampleReport diffs the repo's bundled example (committed Terraform + Ansible
// vs the drifting local state) using the real pipeline. The example is the
// artifact the README shows and CI smoke-tests, so pinning its exact rendered
// output guards against silent regressions in the parser, differ, normalizer,
// or renderers.
func exampleReport(t *testing.T) drift.Report {
	t.Helper()
	// Tests run from the package dir; walk up to the repo root for examples/.
	root := filepath.Join("..", "..")

	tf, err := parse.TerraformDir(filepath.Join(root, "examples", "terraform"))
	if err != nil {
		t.Fatalf("parse terraform: %v", err)
	}
	an, err := parse.AnsibleDir(filepath.Join(root, "examples", "ansible"))
	if err != nil {
		t.Fatalf("parse ansible: %v", err)
	}
	declared := append(tf, an...)

	lp := provider.NewLocalProvider(filepath.Join(root, "examples", "state.json"))
	observed, err := lp.Read(context.Background())
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	return drift.Diff(declared, observed)
}

func TestGoldenExampleReport(t *testing.T) {
	rep := exampleReport(t)
	cases := map[string]string{
		"example_report.golden": rep.UnifiedDiff(),
		"example_patch.golden":  rep.Patch(),
	}
	for name, got := range cases {
		path := filepath.Join("testdata", name)
		if *updateGolden {
			if err := os.MkdirAll("testdata", 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading golden %s (run with -update to create): %v", name, err)
		}
		if got != string(want) {
			t.Errorf("%s mismatch.\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
		}
	}
}

// TestGoldenExampleInvariants pins the high-level drift facts of the example so
// a change to the example fixtures is a deliberate, reviewed act.
func TestGoldenExampleInvariants(t *testing.T) {
	rep := exampleReport(t)
	if got, want := rep.Summary(), "2 added, 2 modified, 1 removed"; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
	if !rep.HasDrift() {
		t.Error("expected the bundled example to drift")
	}
	if len(rep.Fingerprint()) != 12 {
		t.Errorf("fingerprint = %q, want 12 chars", rep.Fingerprint())
	}
}
