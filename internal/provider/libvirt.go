package provider

import (
	"context"
	"encoding/xml"
	"fmt"
	"os/exec"
	"sort"
	"strings"

	"github.com/xj16/driftwatch/internal/drift"
	"github.com/xj16/driftwatch/internal/normalize"
)

// LibvirtProvider reads live domain (VM) state from a local libvirt daemon by
// shelling out to the `virsh` CLI. It maps each defined domain to a
// "libvirt_domain.<name>" resource with the attributes Terraform's libvirt
// provider commonly declares (vcpu, memory, running state).
//
// libvirt/virsh is Linux-only and absent from many CI runners, so LibvirtProvider
// is optional: Available() lets the caller fall back to LocalProvider cleanly
// rather than failing the reconciliation run.
type LibvirtProvider struct {
	// URI is the libvirt connection URI, e.g. "qemu:///system". Empty uses the
	// virsh default.
	URI string
	// runner executes virsh; overridable in tests.
	runner commandRunner
}

// commandRunner abstracts process execution so tests can inject fake output.
type commandRunner func(ctx context.Context, name string, args ...string) ([]byte, error)

func execRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).Output()
}

// NewLibvirtProvider constructs a LibvirtProvider for the given connection URI.
func NewLibvirtProvider(uri string) *LibvirtProvider {
	return &LibvirtProvider{URI: uri, runner: execRunner}
}

// Name implements Provider.
func (p *LibvirtProvider) Name() string { return "libvirt" }

// Available reports whether the virsh binary is on PATH. Callers use this to
// decide whether to activate the libvirt provider or fall back to local state.
func Available() bool {
	_, err := exec.LookPath("virsh")
	return err == nil
}

func (p *LibvirtProvider) virsh(ctx context.Context, args ...string) ([]byte, error) {
	full := args
	if p.URI != "" {
		full = append([]string{"-c", p.URI}, args...)
	}
	run := p.runner
	if run == nil {
		run = execRunner
	}
	return run(ctx, "virsh", full...)
}

// Read implements Provider by listing all domains and describing each one.
func (p *LibvirtProvider) Read(ctx context.Context) ([]drift.Resource, error) {
	out, err := p.virsh(ctx, "list", "--all", "--name")
	if err != nil {
		return nil, fmt.Errorf("virsh list: %w", err)
	}

	var resources []drift.Resource
	for _, line := range strings.Split(string(out), "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		res, err := p.readDomain(ctx, name)
		if err != nil {
			return nil, err
		}
		resources = append(resources, res)
	}
	sort.Slice(resources, func(i, j int) bool {
		return resources[i].Address < resources[j].Address
	})
	return resources, nil
}

// domainXML is the subset of `virsh dumpxml` output Driftwatch interprets.
type domainXML struct {
	XMLName xml.Name `xml:"domain"`
	Name    string   `xml:"name"`
	Memory  struct {
		Value uint64 `xml:",chardata"`
		Unit  string `xml:"unit,attr"`
	} `xml:"memory"`
	VCPU int `xml:"vcpu"`
}

func (p *LibvirtProvider) readDomain(ctx context.Context, name string) (drift.Resource, error) {
	xmlOut, err := p.virsh(ctx, "dumpxml", name)
	if err != nil {
		return drift.Resource{}, fmt.Errorf("virsh dumpxml %s: %w", name, err)
	}
	dom, err := parseDomainXML(xmlOut)
	if err != nil {
		return drift.Resource{}, fmt.Errorf("parsing domain %s: %w", name, err)
	}

	stateOut, _ := p.virsh(ctx, "domstate", name)
	running := strings.TrimSpace(string(stateOut)) == "running"

	// Canonicalize memory to whole MiB so it compares cleanly against the
	// Terraform libvirt provider, which declares `memory` in MiB. libvirt XML
	// reports memory in KiB by default; honor an explicit unit if present.
	unit := dom.Memory.Unit
	if unit == "" {
		unit = "KiB"
	}
	memory := fmt.Sprintf("%d", dom.Memory.Value)
	if mib, ok := normalize.MemoryMiB(memory, unit); ok {
		memory = mib
	}

	return drift.Resource{
		Address: "libvirt_domain." + name,
		Type:    "libvirt_domain",
		Name:    name,
		Attributes: map[string]string{
			"name":    dom.Name,
			"vcpu":    fmt.Sprintf("%d", dom.VCPU),
			"memory":  memory,
			"running": fmt.Sprintf("%t", running),
		},
		Source: "libvirt",
	}, nil
}

// parseDomainXML decodes a libvirt domain XML document. Split out for testing.
func parseDomainXML(data []byte) (domainXML, error) {
	var dom domainXML
	if err := xml.Unmarshal(data, &dom); err != nil {
		return domainXML{}, err
	}
	return dom, nil
}
