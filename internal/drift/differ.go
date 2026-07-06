package drift

// Diff compares the declared resources (parsed from committed Terraform/Ansible)
// against the observed resources (read from a live provider) and returns a
// Report. Comparison is keyed by resource Address and is order-independent.
//
// A resource declared but not observed is Removed; observed but not declared is
// Added; present on both sides with differing attributes is Modified.
func Diff(declared, observed []Resource) Report {
	declaredByAddr := index(declared)
	observedByAddr := index(observed)

	seen := make(map[string]bool, len(declaredByAddr)+len(observedByAddr))
	var rep Report

	for addr, dec := range declaredByAddr {
		seen[addr] = true
		obs, ok := observedByAddr[addr]
		if !ok {
			rep.Diffs = append(rep.Diffs, ResourceDiff{Address: addr, Kind: Removed})
			continue
		}
		attrDiffs := diffAttributes(dec.Attributes, obs.Attributes)
		if len(attrDiffs) == 0 {
			rep.Diffs = append(rep.Diffs, ResourceDiff{Address: addr, Kind: NoChange})
			continue
		}
		rep.Diffs = append(rep.Diffs, ResourceDiff{
			Address:    addr,
			Kind:       Modified,
			Attributes: attrDiffs,
		})
	}

	for addr := range observedByAddr {
		if seen[addr] {
			continue
		}
		rep.Diffs = append(rep.Diffs, ResourceDiff{Address: addr, Kind: Added})
	}

	return rep
}

// index builds an address→resource map. On duplicate addresses the last one
// wins, which mirrors how a provider's flattened state would collapse them.
func index(rs []Resource) map[string]Resource {
	m := make(map[string]Resource, len(rs))
	for _, r := range rs {
		m[r.Address] = r
	}
	return m
}

// diffAttributes returns the attribute-level differences between two maps.
// Keys present only on the declared side report an empty Observed; keys present
// only on the observed side report an empty Declared.
func diffAttributes(declared, observed map[string]string) []AttributeDiff {
	var diffs []AttributeDiff
	seen := make(map[string]bool, len(declared)+len(observed))

	for k, dv := range declared {
		seen[k] = true
		ov, ok := observed[k]
		if !ok {
			diffs = append(diffs, AttributeDiff{Key: k, Declared: dv})
			continue
		}
		if dv != ov {
			diffs = append(diffs, AttributeDiff{Key: k, Declared: dv, Observed: ov})
		}
	}
	for k, ov := range observed {
		if seen[k] {
			continue
		}
		diffs = append(diffs, AttributeDiff{Key: k, Observed: ov})
	}
	return diffs
}
