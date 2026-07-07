package drift

import (
	"fmt"
	"sort"
	"strings"

	"github.com/sergi/go-diff/diffmatchpatch"
)

// Patch renders the drift as a real, Git-style unified diff — the kind `git
// diff` produces and that renders with syntax highlighting in a GitHub PR or
// GitLab MR body. Each drifted resource becomes a file-style hunk:
//
//	--- declared/<address>   (what Git believes)
//	+++ observed/<address>   (reality)
//	@@ ... @@
//	 unchanged attribute
//	-declared-only value
//	+observed-only value
//
// Added and Removed resources render as whole-file additions/deletions. The
// output is deterministic (resources and attributes sorted by name) so the same
// drift always produces byte-identical patches — important for the dedup hash.
//
// Unlike UnifiedDiff (the compact +/-/~ human summary), Patch is a syntactically
// valid unified diff, computed with sergi/go-diff's line differ.
func (rep Report) Patch() string {
	var b strings.Builder
	for _, d := range rep.Changed() {
		switch d.Kind {
		case Added:
			writeFileHunk(&b, d.Address, "", renderAttrsAdded(d))
		case Removed:
			writeFileHunk(&b, d.Address, renderAttrsRemoved(d), "")
		case Modified:
			declared, observed := renderModified(d)
			writeFileHunk(&b, d.Address, declared, observed)
		}
	}
	return b.String()
}

// writeFileHunk emits a single unified-diff file section comparing the declared
// text against the observed text for one resource address.
func writeFileHunk(b *strings.Builder, address, declared, observed string) {
	fmt.Fprintf(b, "--- a/%s\n", address)
	fmt.Fprintf(b, "+++ b/%s\n", address)
	b.WriteString(unifiedHunk(declared, observed))
}

// renderModified returns the declared-side and observed-side multiline text for
// a Modified resource. Attributes are sorted so the diff is stable, and each
// attribute contributes a line on whichever side(s) it has a value.
func renderModified(d ResourceDiff) (declared, observed string) {
	attrs := append([]AttributeDiff(nil), d.Attributes...)
	sort.Slice(attrs, func(i, j int) bool { return attrs[i].Key < attrs[j].Key })

	var dl, ol []string
	for _, a := range attrs {
		if a.Declared != "" {
			dl = append(dl, fmt.Sprintf("%s = %q", a.Key, a.Declared))
		}
		if a.Observed != "" {
			ol = append(ol, fmt.Sprintf("%s = %q", a.Key, a.Observed))
		}
	}
	return strings.Join(dl, "\n"), strings.Join(ol, "\n")
}

func renderAttrsAdded(d ResourceDiff) string {
	// Added/Removed diffs carry no per-attribute detail from the differ, so the
	// hunk body is a single explanatory line — still valid unified-diff content.
	return fmt.Sprintf("resource %s is present live but undeclared in Git", d.Address)
}

func renderAttrsRemoved(d ResourceDiff) string {
	return fmt.Sprintf("resource %s is declared in Git but missing live", d.Address)
}

// unifiedHunk computes a single @@ hunk covering the whole (small) attribute
// body. Because resources have few attributes we do not attempt to split into
// multiple hunks; one hunk with full context is the clearest representation.
func unifiedHunk(before, after string) string {
	dmp := diffmatchpatch.New()

	beforeLines, afterLines, lineArray := dmp.DiffLinesToChars(before, after)
	diffs := dmp.DiffMain(beforeLines, afterLines, false)
	diffs = dmp.DiffCharsToLines(diffs, lineArray)

	var body strings.Builder
	var oldCount, newCount int
	for _, diff := range diffs {
		for _, line := range splitKeepingContent(diff.Text) {
			switch diff.Type {
			case diffmatchpatch.DiffEqual:
				body.WriteString(" " + line + "\n")
				oldCount++
				newCount++
			case diffmatchpatch.DiffDelete:
				body.WriteString("-" + line + "\n")
				oldCount++
			case diffmatchpatch.DiffInsert:
				body.WriteString("+" + line + "\n")
				newCount++
			}
		}
	}

	oldStart := 1
	newStart := 1
	if oldCount == 0 {
		oldStart = 0
	}
	if newCount == 0 {
		newStart = 0
	}
	header := fmt.Sprintf("@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
	return header + body.String()
}

// splitKeepingContent splits a diff segment into individual lines, dropping the
// trailing empty element that Split produces for text ending in a newline.
func splitKeepingContent(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
