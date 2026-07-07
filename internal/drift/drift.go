// Package drift defines the core domain model shared across Driftwatch:
// resources, the observed vs. declared comparison, and the resulting report.
//
// A "resource" is a provider-agnostic bag of attributes keyed by a stable
// address (for example "libvirt_domain.web" or "ansible.service.nginx").
// Both the declared side (parsed from committed Terraform/Ansible) and the
// observed side (read from a live provider) are expressed as Resources so the
// differ can compare them uniformly.
package drift

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// ChangeKind classifies how a single resource has drifted.
type ChangeKind int

const (
	// NoChange means the declared and observed resources are identical.
	NoChange ChangeKind = iota
	// Added means the resource exists live but is not declared in Git.
	Added
	// Removed means the resource is declared in Git but is missing live.
	Removed
	// Modified means the resource exists on both sides with differing attributes.
	Modified
)

func (k ChangeKind) String() string {
	switch k {
	case NoChange:
		return "no-change"
	case Added:
		return "added"
	case Removed:
		return "removed"
	case Modified:
		return "modified"
	default:
		return "unknown"
	}
}

// Resource is a provider-agnostic representation of an infrastructure object.
type Resource struct {
	// Address is the stable, unique identifier, e.g. "libvirt_domain.web".
	Address string
	// Type is the provider resource type, e.g. "libvirt_domain".
	Type string
	// Name is the local name of the resource, e.g. "web".
	Name string
	// Attributes holds normalized key/value pairs. Values are stringified so
	// that HCL, YAML, and live-provider values can be compared consistently.
	Attributes map[string]string
	// Source records where the declaration came from (file path or provider).
	Source string
}

// Clone returns a deep copy of the resource so callers can mutate freely.
func (r Resource) Clone() Resource {
	attrs := make(map[string]string, len(r.Attributes))
	for k, v := range r.Attributes {
		attrs[k] = v
	}
	r.Attributes = attrs
	return r
}

// AttributeDiff describes a single attribute-level change on a resource.
type AttributeDiff struct {
	Key      string
	Declared string // value in Git (empty if attribute was added live)
	Observed string // value live (empty if attribute was removed live)
}

// ResourceDiff is the drift computed for a single resource address.
type ResourceDiff struct {
	Address    string
	Kind       ChangeKind
	Attributes []AttributeDiff // populated only for Modified resources
}

// Report is the full drift result for one reconciliation run.
type Report struct {
	Diffs []ResourceDiff
}

// HasDrift reports whether any resource changed.
func (rep Report) HasDrift() bool {
	for _, d := range rep.Diffs {
		if d.Kind != NoChange {
			return true
		}
	}
	return false
}

// Changed returns only the resource diffs that represent real drift, sorted by
// address for deterministic output.
func (rep Report) Changed() []ResourceDiff {
	out := make([]ResourceDiff, 0, len(rep.Diffs))
	for _, d := range rep.Diffs {
		if d.Kind != NoChange {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Address < out[j].Address })
	return out
}

// Summary returns a one-line human summary such as
// "2 added, 1 modified, 0 removed".
func (rep Report) Summary() string {
	var added, removed, modified int
	for _, d := range rep.Diffs {
		switch d.Kind {
		case Added:
			added++
		case Removed:
			removed++
		case Modified:
			modified++
		}
	}
	return fmt.Sprintf("%d added, %d modified, %d removed", added, modified, removed)
}

// Fingerprint returns a short, stable content hash of the drift. Two runs that
// observe the same drift produce the same fingerprint, so a long-running
// service can reuse a single branch/PR (driftwatch/<fingerprint>) while the
// drift persists instead of opening a fresh PR on every scheduler tick. The
// hash is taken over the canonical unified patch, which is deterministic.
func (rep Report) Fingerprint() string {
	sum := sha256.Sum256([]byte(rep.Patch()))
	return hex.EncodeToString(sum[:])[:12]
}

// UnifiedDiff renders the drift as a Git-style unified diff suitable for a
// merge-request body. Declared state is the "-" side (what Git believes) and
// observed state is the "+" side (reality). The output is deterministic.
func (rep Report) UnifiedDiff() string {
	var b strings.Builder
	for _, d := range rep.Changed() {
		switch d.Kind {
		case Added:
			fmt.Fprintf(&b, "+ resource %q (present live, undeclared in Git)\n", d.Address)
		case Removed:
			fmt.Fprintf(&b, "- resource %q (declared in Git, missing live)\n", d.Address)
		case Modified:
			fmt.Fprintf(&b, "~ resource %q\n", d.Address)
			keys := d.Attributes
			sort.Slice(keys, func(i, j int) bool { return keys[i].Key < keys[j].Key })
			for _, a := range keys {
				if a.Declared != "" {
					fmt.Fprintf(&b, "    - %s = %q\n", a.Key, a.Declared)
				}
				if a.Observed != "" {
					fmt.Fprintf(&b, "    + %s = %q\n", a.Key, a.Observed)
				}
			}
		}
	}
	return b.String()
}
