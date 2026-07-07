//go:build js && wasm

// Command driftwatch-wasm compiles Driftwatch's parse + drift + normalize core
// to WebAssembly and exposes it to the browser as a single JS function,
// driftwatchDiff(terraformHCL, ansibleYAML, liveStateJSON). This is the exact
// same Go code the CLI runs — no re-implementation — so the in-browser
// playground is a faithful demo of the real engine, running entirely
// client-side with no server and no credentials.
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/xj16/driftwatch/internal/drift"
	"github.com/xj16/driftwatch/internal/parse"
	"github.com/xj16/driftwatch/internal/provider"
)

func main() {
	js.Global().Set("driftwatchDiff", js.FuncOf(diff))
	// Block forever so the exported function stays callable for the page's life.
	select {}
}

// result is the JSON payload returned to JavaScript.
type result struct {
	OK          bool         `json:"ok"`
	Error       string       `json:"error,omitempty"`
	HasDrift    bool         `json:"hasDrift"`
	Summary     string       `json:"summary"`
	Report      string       `json:"report"`      // compact +/-/~ human summary
	Patch       string       `json:"patch"`       // true unified diff
	Fingerprint string       `json:"fingerprint"` // stable dedup id
	Counts      counts       `json:"counts"`
	Changes     []changeJSON `json:"changes"`
}

type counts struct {
	Added    int `json:"added"`
	Removed  int `json:"removed"`
	Modified int `json:"modified"`
	Declared int `json:"declared"`
	Observed int `json:"observed"`
}

type changeJSON struct {
	Address    string     `json:"address"`
	Kind       string     `json:"kind"`
	Attributes []attrJSON `json:"attributes,omitempty"`
}

type attrJSON struct {
	Key      string `json:"key"`
	Declared string `json:"declared"`
	Observed string `json:"observed"`
}

// diff is the js.Func exposed as window.driftwatchDiff. It accepts three string
// args (terraform, ansible, stateJSON) and returns a JSON string.
func diff(_ js.Value, args []js.Value) any {
	if len(args) < 3 {
		return toJSON(result{Error: "expected 3 arguments: terraform, ansible, stateJSON"})
	}
	tfSrc := args[0].String()
	ansibleSrc := args[1].String()
	stateSrc := args[2].String()

	var declared []drift.Resource
	if len(tfSrc) > 0 {
		tf, err := parse.TerraformBytes([]byte(tfSrc), "playground.tf")
		if err != nil {
			return toJSON(result{Error: "terraform: " + err.Error()})
		}
		declared = append(declared, tf...)
	}
	if len(ansibleSrc) > 0 {
		an, err := parse.AnsibleBytes([]byte(ansibleSrc), "playground.yml")
		if err != nil {
			return toJSON(result{Error: "ansible: " + err.Error()})
		}
		declared = append(declared, an...)
	}

	observed, err := provider.ParseStateJSON([]byte(stateSrc))
	if err != nil {
		return toJSON(result{Error: "state: " + err.Error()})
	}

	rep := drift.Diff(declared, observed)

	res := result{
		OK:          true,
		HasDrift:    rep.HasDrift(),
		Summary:     rep.Summary(),
		Report:      rep.UnifiedDiff(),
		Patch:       rep.Patch(),
		Fingerprint: rep.Fingerprint(),
		Counts: counts{
			Declared: len(declared),
			Observed: len(observed),
		},
	}
	for _, d := range rep.Changed() {
		cj := changeJSON{Address: d.Address, Kind: d.Kind.String()}
		switch d.Kind {
		case drift.Added:
			res.Counts.Added++
		case drift.Removed:
			res.Counts.Removed++
		case drift.Modified:
			res.Counts.Modified++
		}
		for _, a := range d.Attributes {
			cj.Attributes = append(cj.Attributes, attrJSON{Key: a.Key, Declared: a.Declared, Observed: a.Observed})
		}
		res.Changes = append(res.Changes, cj)
	}
	return toJSON(res)
}

func toJSON(r result) string {
	b, err := json.Marshal(r)
	if err != nil {
		return `{"ok":false,"error":"internal marshal error"}`
	}
	return string(b)
}
