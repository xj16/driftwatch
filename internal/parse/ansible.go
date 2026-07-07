package parse

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/xj16/driftwatch/internal/drift"
	"gopkg.in/yaml.v3"
)

// ansiblePlay mirrors the top-level structure of an Ansible playbook: a list of
// plays, each with a list of tasks. Only the fields Driftwatch reasons about
// are modeled; unknown keys are ignored by the YAML decoder.
type ansiblePlay struct {
	Name  string           `yaml:"name"`
	Hosts string           `yaml:"hosts"`
	Tasks []map[string]any `yaml:"tasks"`
}

// knownModules maps common Ansible module names to a canonical drift Type. A
// task using one of these modules becomes a declared resource keyed by the
// task's target (name/pkg/path/etc.).
var knownModules = map[string]string{
	"service":                 "ansible_service",
	"ansible.builtin.service": "ansible_service",
	"systemd":                 "ansible_service",
	"package":                 "ansible_package",
	"ansible.builtin.package": "ansible_package",
	"apt":                     "ansible_package",
	"yum":                     "ansible_package",
	"file":                    "ansible_file",
	"ansible.builtin.file":    "ansible_file",
	"copy":                    "ansible_file",
	"user":                    "ansible_user",
	"ansible.builtin.user":    "ansible_user",
}

// nameKeys are the module argument keys, in priority order, used to derive a
// resource's local name from a task's arguments.
var nameKeys = []string{"name", "pkg", "path", "dest", "user"}

// AnsibleDir parses every *.yml/*.yaml playbook in dir (non-recursively).
func AnsibleDir(dir string) ([]drift.Resource, error) {
	var matches []string
	for _, ext := range []string{"*.yml", "*.yaml"} {
		m, err := filepath.Glob(filepath.Join(dir, ext))
		if err != nil {
			return nil, fmt.Errorf("globbing %s: %w", dir, err)
		}
		matches = append(matches, m...)
	}
	sort.Strings(matches)

	var resources []drift.Resource
	for _, path := range matches {
		rs, err := AnsibleFile(path)
		if err != nil {
			return nil, err
		}
		resources = append(resources, rs...)
	}
	return resources, nil
}

// AnsibleFile parses a single Ansible playbook file into resources.
func AnsibleFile(path string) ([]drift.Resource, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return parseAnsible(src, path)
}

// AnsibleBytes parses an Ansible playbook from an in-memory source. filename is
// used only for diagnostics. It lets callers (the WASM playground, tests) parse
// a playbook without a file on disk.
func AnsibleBytes(src []byte, filename string) ([]drift.Resource, error) {
	return parseAnsible(src, filename)
}

// parseAnsible is the byte-level entry point for the Ansible parser.
func parseAnsible(src []byte, filename string) ([]drift.Resource, error) {
	var plays []ansiblePlay
	if err := yaml.Unmarshal(src, &plays); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", filename, err)
	}

	var resources []drift.Resource
	for _, play := range plays {
		for _, task := range play.Tasks {
			res, ok := taskToResource(task, filename)
			if ok {
				resources = append(resources, res)
			}
		}
	}
	return resources, nil
}

// taskToResource converts a single Ansible task map into a drift.Resource. It
// returns ok=false for tasks that use no recognized module.
func taskToResource(task map[string]any, filename string) (drift.Resource, bool) {
	taskName, _ := task["name"].(string)

	for key, val := range task {
		canonical, ok := knownModules[key]
		if !ok {
			continue
		}
		args := normalizeArgs(val)
		local := deriveName(args)
		if local == "" {
			local = sanitize(taskName)
		}
		if local == "" {
			continue
		}
		res := drift.Resource{
			Address:    canonical + "." + local,
			Type:       canonical,
			Name:       local,
			Attributes: map[string]string{},
			Source:     filename,
		}
		for k, v := range args {
			res.Attributes[k] = stringifyAny(v)
		}
		return res, true
	}
	return drift.Resource{}, false
}

// normalizeArgs coerces a module's argument value into a map. Ansible allows
// both the shorthand string form ("nginx") and the full mapping form.
func normalizeArgs(val any) map[string]any {
	switch t := val.(type) {
	case map[string]any:
		return t
	case string:
		return map[string]any{"name": t}
	default:
		return map[string]any{}
	}
}

// deriveName picks a resource's local name from its arguments using nameKeys.
func deriveName(args map[string]any) string {
	for _, k := range nameKeys {
		if v, ok := args[k]; ok {
			if s := stringifyAny(v); s != "" {
				return sanitize(s)
			}
		}
	}
	return ""
}

// sanitize turns an arbitrary label into a stable resource-address segment.
func sanitize(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, "/", "_")
	return strings.Trim(s, "_")
}

// stringifyAny renders a decoded YAML value into the same stable string form
// the Terraform parser uses, so both sides compare cleanly.
func stringifyAny(v any) string {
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
	case int:
		return fmt.Sprintf("%d", t)
	case int64:
		return fmt.Sprintf("%d", t)
	case float64:
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t))
		}
		return fmt.Sprintf("%g", t)
	case []any:
		parts := make([]string, 0, len(t))
		for _, e := range t {
			parts = append(parts, stringifyAny(e))
		}
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		parts := make([]string, 0, len(t))
		for k, e := range t {
			parts = append(parts, fmt.Sprintf("%s=%s", k, stringifyAny(e)))
		}
		sort.Strings(parts)
		return "{" + strings.Join(parts, ",") + "}"
	default:
		return fmt.Sprintf("%v", t)
	}
}
