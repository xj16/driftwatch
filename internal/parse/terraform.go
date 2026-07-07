// Package parse turns committed infrastructure-as-code files into the
// provider-agnostic drift.Resource model. It supports Terraform HCL and a
// pragmatic subset of Ansible YAML playbooks.
package parse

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/xj16/driftwatch/internal/drift"
	"github.com/zclconf/go-cty/cty"
)

// TerraformDir parses every *.tf file in dir (non-recursively) and returns the
// declared resources. Files that fail to parse produce an error that names the
// offending file so operators can fix the source.
func TerraformDir(dir string) ([]drift.Resource, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "*.tf"))
	if err != nil {
		return nil, fmt.Errorf("globbing %s: %w", dir, err)
	}
	sort.Strings(matches)

	var resources []drift.Resource
	for _, path := range matches {
		rs, err := TerraformFile(path)
		if err != nil {
			return nil, err
		}
		resources = append(resources, rs...)
	}
	return resources, nil
}

// TerraformFile parses a single Terraform HCL file into resources.
func TerraformFile(path string) ([]drift.Resource, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return parseTerraform(src, path)
}

// TerraformBytes parses Terraform HCL from an in-memory source. filename is used
// only for diagnostics. It lets callers (the WASM playground, tests) parse HCL
// without a file on disk.
func TerraformBytes(src []byte, filename string) ([]drift.Resource, error) {
	return parseTerraform(src, filename)
}

// parseTerraform is the byte-level entry point, split out so tests can feed
// source directly without touching the filesystem.
func parseTerraform(src []byte, filename string) ([]drift.Resource, error) {
	f, diags := hclsyntax.ParseConfig(src, filename, hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		return nil, fmt.Errorf("parsing %s: %s", filename, diags.Error())
	}

	body, ok := f.Body.(*hclsyntax.Body)
	if !ok {
		return nil, fmt.Errorf("parsing %s: unexpected body type", filename)
	}

	var resources []drift.Resource
	for _, block := range body.Blocks {
		if block.Type != "resource" || len(block.Labels) != 2 {
			continue
		}
		rType, rName := block.Labels[0], block.Labels[1]
		res := drift.Resource{
			Address:    rType + "." + rName,
			Type:       rType,
			Name:       rName,
			Attributes: map[string]string{},
			Source:     filename,
		}
		for name, attr := range block.Body.Attributes {
			val, vdiags := attr.Expr.Value(nil)
			if vdiags.HasErrors() {
				// Expressions that reference variables/other resources cannot
				// be resolved statically; record the raw source instead of
				// failing the whole run.
				res.Attributes[name] = rawExprText(src, attr.Expr.Range())
				continue
			}
			res.Attributes[name] = stringifyCty(val)
		}
		resources = append(resources, res)
	}
	return resources, nil
}

// rawExprText extracts the literal source text covered by an expression range.
func rawExprText(src []byte, rng hcl.Range) string {
	start, end := rng.Start.Byte, rng.End.Byte
	if start < 0 || end > len(src) || start > end {
		return ""
	}
	return strings.TrimSpace(string(src[start:end]))
}

// stringifyCty converts a resolved cty value to a stable string form so it can
// be compared against provider-reported attribute strings.
func stringifyCty(v cty.Value) string {
	if v.IsNull() {
		return ""
	}
	switch v.Type() {
	case cty.String:
		return v.AsString()
	case cty.Bool:
		if v.True() {
			return "true"
		}
		return "false"
	case cty.Number:
		bf := v.AsBigFloat()
		if bf.IsInt() {
			i, _ := bf.Int64()
			return fmt.Sprintf("%d", i)
		}
		return bf.Text('f', -1)
	}

	if v.Type().IsTupleType() || v.Type().IsListType() || v.Type().IsSetType() {
		var parts []string
		for it := v.ElementIterator(); it.Next(); {
			_, ev := it.Element()
			parts = append(parts, stringifyCty(ev))
		}
		return "[" + strings.Join(parts, ",") + "]"
	}
	if v.Type().IsObjectType() || v.Type().IsMapType() {
		var parts []string
		for it := v.ElementIterator(); it.Next(); {
			k, ev := it.Element()
			parts = append(parts, fmt.Sprintf("%s=%s", k.AsString(), stringifyCty(ev)))
		}
		sort.Strings(parts)
		return "{" + strings.Join(parts, ",") + "}"
	}
	return v.GoString()
}
