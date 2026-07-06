// Package provider defines the contract for reading the live state of managed
// infrastructure and ships a local file-backed demo provider so Driftwatch runs
// end-to-end with no cloud account or credentials.
package provider

import (
	"context"

	"github.com/xj16/driftwatch/internal/drift"
)

// Provider reads the observed (live) state of infrastructure. Implementations
// talk to a real backend (libvirt, a cloud API, an SSH inventory, ...) and
// return the current resources as the provider-agnostic drift model.
//
// Implementations must be safe to call repeatedly; the scheduler invokes Read
// once per reconciliation tick.
type Provider interface {
	// Name identifies the provider in logs and reports.
	Name() string
	// Read returns the current live resources. The context bounds the call so
	// a slow backend cannot stall the scheduler indefinitely.
	Read(ctx context.Context) ([]drift.Resource, error)
}
