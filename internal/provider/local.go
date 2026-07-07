package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/xj16/driftwatch/internal/drift"
)

// LocalProvider is a file-backed provider that reads "live" state from a JSON
// snapshot on disk. It stands in for a real infrastructure provider (libvirt,
// AWS, ...) so Driftwatch can be demonstrated and tested with zero external
// dependencies or credentials.
//
// The JSON schema is intentionally the same shape as drift.Resource so a demo
// state file is trivial to author and diff by hand. See examples/state.json.
type LocalProvider struct {
	// Path is the JSON state file describing the current live resources.
	Path string
}

// stateFile is the on-disk representation of a LocalProvider snapshot.
type stateFile struct {
	Resources []stateResource `json:"resources"`
}

type stateResource struct {
	Address    string            `json:"address"`
	Type       string            `json:"type"`
	Name       string            `json:"name"`
	Attributes map[string]string `json:"attributes"`
}

// NewLocalProvider constructs a LocalProvider backed by the given JSON file.
func NewLocalProvider(path string) *LocalProvider {
	return &LocalProvider{Path: path}
}

// Name implements Provider.
func (p *LocalProvider) Name() string { return "local" }

// Read implements Provider by decoding the JSON snapshot into resources.
func (p *LocalProvider) Read(ctx context.Context) ([]drift.Resource, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p.Path)
	if err != nil {
		return nil, fmt.Errorf("reading state file %s: %w", p.Path, err)
	}
	return decodeStateJSON(raw, "local:"+p.Path)
}

// ParseStateJSON decodes a local-provider state snapshot from an in-memory JSON
// document into resources. It is the file-less counterpart of LocalProvider.Read
// used by the WASM playground and tests.
func ParseStateJSON(raw []byte) ([]drift.Resource, error) {
	return decodeStateJSON(raw, "local:inline")
}

// decodeStateJSON is the shared decoder for both the file- and bytes-based
// entry points.
func decodeStateJSON(raw []byte, source string) ([]drift.Resource, error) {
	var sf stateFile
	if err := json.Unmarshal(raw, &sf); err != nil {
		return nil, fmt.Errorf("parsing state json: %w", err)
	}

	resources := make([]drift.Resource, 0, len(sf.Resources))
	for _, r := range sf.Resources {
		addr := r.Address
		if addr == "" && r.Type != "" && r.Name != "" {
			addr = r.Type + "." + r.Name
		}
		attrs := r.Attributes
		if attrs == nil {
			attrs = map[string]string{}
		}
		resources = append(resources, drift.Resource{
			Address:    addr,
			Type:       r.Type,
			Name:       r.Name,
			Attributes: attrs,
			Source:     source,
		})
	}
	sort.Slice(resources, func(i, j int) bool {
		return resources[i].Address < resources[j].Address
	})
	return resources, nil
}
