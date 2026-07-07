package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/xj16/driftwatch/internal/drift"
)

// TFStateProvider reads live infrastructure state from Terraform's own state,
// either a raw `.tfstate` file or the richer output of `terraform show -json`.
// This lets Driftwatch diff committed HCL against the reality Terraform itself
// observed on its last apply/refresh — the authoritative source for a
// "Terraform drift detector", far stronger than a hand-maintained snapshot.
//
// Both JSON shapes are supported transparently:
//
//   - raw state (version 4): top-level "resources[].instances[].attributes"
//   - plan/show JSON:        "values.root_module" with nested "child_modules"
//
// Each managed resource instance becomes a drift.Resource whose address matches
// the Terraform address (e.g. "libvirt_domain.web", or
// "module.net.libvirt_network.app_net"), so it lines up directly with the
// addresses the HCL parser produces.
type TFStateProvider struct {
	// Path is the .tfstate file or a file containing `terraform show -json`.
	Path string
	// AttributeAllowlist, when non-empty, restricts the attributes mapped from
	// each resource to this set. Terraform state carries dozens of computed
	// attributes (ids, timestamps, ...) that are not declared in HCL and would
	// otherwise show as spurious drift; an allowlist keeps the comparison to the
	// attributes the operator actually manages. Empty means "map everything".
	AttributeAllowlist []string
}

// NewTFStateProvider constructs a TFStateProvider for the given state file.
func NewTFStateProvider(path string, allowlist ...string) *TFStateProvider {
	return &TFStateProvider{Path: path, AttributeAllowlist: allowlist}
}

// Name implements Provider.
func (p *TFStateProvider) Name() string { return "tfstate" }

// Read implements Provider by decoding the Terraform state and flattening its
// managed resource instances into drift.Resources.
func (p *TFStateProvider) Read(ctx context.Context) ([]drift.Resource, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p.Path)
	if err != nil {
		return nil, fmt.Errorf("reading tfstate %s: %w", p.Path, err)
	}
	return p.parse(raw)
}

// parse is the byte-level entry point, split out so tests can feed JSON directly.
func (p *TFStateProvider) parse(raw []byte) ([]drift.Resource, error) {
	var doc tfDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parsing tfstate %s: %w", p.Path, err)
	}

	var resources []drift.Resource
	// Prefer the plan/show JSON shape when present (it is unambiguous about
	// module structure); fall back to raw state otherwise.
	if doc.Values != nil && doc.Values.RootModule != nil {
		resources = p.fromModule(doc.Values.RootModule, "")
	} else {
		resources = p.fromRawState(doc.Resources)
	}

	sort.Slice(resources, func(i, j int) bool {
		return resources[i].Address < resources[j].Address
	})
	return resources, nil
}

// tfDocument covers both the raw state and the show-json shapes; only the fields
// Driftwatch reads are modeled and the rest are ignored by the decoder.
type tfDocument struct {
	// show-json shape
	Values *tfValues `json:"values"`
	// raw-state shape
	Resources []tfRawResource `json:"resources"`
}

type tfValues struct {
	RootModule *tfModule `json:"root_module"`
}

type tfModule struct {
	Address      string      `json:"address"`
	Resources    []tfShowRes `json:"resources"`
	ChildModules []*tfModule `json:"child_modules"`
}

type tfShowRes struct {
	Address string         `json:"address"`
	Mode    string         `json:"mode"`
	Type    string         `json:"type"`
	Name    string         `json:"name"`
	Values  map[string]any `json:"values"`
}

type tfRawResource struct {
	Module    string          `json:"module"`
	Mode      string          `json:"mode"`
	Type      string          `json:"type"`
	Name      string          `json:"name"`
	Instances []tfRawInstance `json:"instances"`
}

type tfRawInstance struct {
	IndexKey   any            `json:"index_key"`
	Attributes map[string]any `json:"attributes"`
}

// fromModule flattens a show-json module (and its children) into resources.
func (p *TFStateProvider) fromModule(m *tfModule, _ string) []drift.Resource {
	var out []drift.Resource
	for _, r := range m.Resources {
		if r.Mode != "" && r.Mode != "managed" {
			continue // data sources are not managed reality
		}
		addr := r.Address
		if addr == "" {
			addr = r.Type + "." + r.Name
		}
		out = append(out, drift.Resource{
			Address:    addr,
			Type:       r.Type,
			Name:       r.Name,
			Attributes: p.mapAttrs(r.Values),
			Source:     "tfstate:" + p.Path,
		})
	}
	for _, child := range m.ChildModules {
		out = append(out, p.fromModule(child, "")...)
	}
	return out
}

// fromRawState flattens raw `.tfstate` resources (with instances) into resources.
func (p *TFStateProvider) fromRawState(rs []tfRawResource) []drift.Resource {
	var out []drift.Resource
	for _, r := range rs {
		if r.Mode != "" && r.Mode != "managed" {
			continue
		}
		for _, inst := range r.Instances {
			addr := addressFor(r.Module, r.Type, r.Name, inst.IndexKey)
			out = append(out, drift.Resource{
				Address:    addr,
				Type:       r.Type,
				Name:       r.Name,
				Attributes: p.mapAttrs(inst.Attributes),
				Source:     "tfstate:" + p.Path,
			})
		}
	}
	return out
}

// addressFor builds a Terraform-style address, honoring the module path and any
// count/for_each index key.
func addressFor(module, typ, name string, indexKey any) string {
	addr := typ + "." + name
	if idx := indexSuffix(indexKey); idx != "" {
		addr += idx
	}
	if module != "" {
		addr = module + "." + addr
	}
	return addr
}

func indexSuffix(indexKey any) string {
	switch k := indexKey.(type) {
	case nil:
		return ""
	case string:
		return fmt.Sprintf("[%q]", k)
	case float64:
		return fmt.Sprintf("[%d]", int64(k))
	default:
		return fmt.Sprintf("[%v]", k)
	}
}

// mapAttrs converts a Terraform attribute map into the stringified drift form,
// applying the allowlist when configured. Nested/complex attributes are
// stringified with the same conventions as the HCL parser so both sides align.
func (p *TFStateProvider) mapAttrs(values map[string]any) map[string]string {
	allow := p.allowSet()
	attrs := make(map[string]string, len(values))
	for k, v := range values {
		if allow != nil {
			if _, ok := allow[k]; !ok {
				continue
			}
		}
		attrs[k] = stringifyJSON(v)
	}
	return attrs
}

func (p *TFStateProvider) allowSet() map[string]struct{} {
	if len(p.AttributeAllowlist) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(p.AttributeAllowlist))
	for _, a := range p.AttributeAllowlist {
		set[a] = struct{}{}
	}
	return set
}

// stringifyJSON renders a decoded JSON value into the stable string form the
// rest of Driftwatch uses (matching the Terraform/Ansible stringifiers), so a
// tfstate number, bool, list, or object compares cleanly against the declared
// side after normalization.
func stringifyJSON(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case float64:
		// JSON numbers decode to float64; render integers without a point.
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return t.String()
	case []any:
		parts := make([]string, 0, len(t))
		for _, e := range t {
			parts = append(parts, stringifyJSON(e))
		}
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		parts := make([]string, 0, len(t))
		for k, e := range t {
			parts = append(parts, fmt.Sprintf("%s=%s", k, stringifyJSON(e)))
		}
		sort.Strings(parts)
		return "{" + strings.Join(parts, ",") + "}"
	default:
		return fmt.Sprintf("%v", t)
	}
}
