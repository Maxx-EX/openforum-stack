// Package modules implements the edition manifest system: every released
// package (lite/standard/pro/full/enterprise) is described by an edition.yaml
// that declares resources, services and which feature modules are on.
//
// The point is that operators never edit code to change what they get — they
// pick an edition, and the API enables exactly those module keys at boot.
package modules

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Manifest mirrors editions/*/edition.yaml.
type Manifest struct {
	APIVersion string `yaml:"apiVersion" json:"apiVersion"`
	Kind       string `yaml:"kind" json:"kind"`
	Metadata   struct {
		Name        string `yaml:"name" json:"name"`
		DisplayName string `yaml:"displayName" json:"display_name"`
		Description string `yaml:"description" json:"description"`
		MinVersion  string `yaml:"minVersion" json:"min_version"`
	} `yaml:"metadata" json:"metadata"`
	Spec struct {
		Resources struct {
			CPU    float64 `yaml:"cpu" json:"cpu"`
			Memory int     `yaml:"memory" json:"memory"`
			Disk   int     `yaml:"disk" json:"disk"`
		} `yaml:"resources" json:"resources"`
		Services []string `yaml:"services" json:"services"`
		Modules  struct {
			Enabled  ModuleSet `yaml:"enabled" json:"enabled"`
			Disabled []string  `yaml:"disabled" json:"disabled"`
		} `yaml:"modules" json:"modules"`
		Features map[string]bool `yaml:"features" json:"features"`
		Profiles struct {
			Compose []string `yaml:"compose" json:"compose"`
		} `yaml:"profiles" json:"profiles"`
	} `yaml:"spec" json:"spec"`
}

// ModuleSet accepts either an explicit list or the wildcard "*", which means
// "every module this binary knows about" (the enterprise edition uses it).
type ModuleSet struct {
	All  bool     `json:"all"`
	List []string `json:"list,omitempty"`
}

// UnmarshalYAML lets one field hold both `enabled: "*"` and a YAML list.
func (m *ModuleSet) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		if node.Value == "*" {
			m.All = true
			return nil
		}
		if node.Value == "" || node.Value == "null" {
			return nil
		}
		return fmt.Errorf("modules.enabled must be a list or \"*\", got %q", node.Value)
	}
	var list []string
	if err := node.Decode(&list); err != nil {
		return err
	}
	m.List = list
	return nil
}

// MarshalYAML keeps round-tripping readable.
func (m ModuleSet) MarshalYAML() (interface{}, error) {
	if m.All {
		return "*", nil
	}
	return m.List, nil
}

// Name is the short edition id ("pro"), which is also the directory name.
func (m *Manifest) Name() string { return m.Metadata.Name }

// Load reads one manifest from disk.
func Load(dir string) (*Manifest, error) {
	path := filepath.Join(dir, "edition.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read edition manifest: %w", err)
	}
	var m Manifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if m.Metadata.Name == "" {
		return nil, fmt.Errorf("%s: metadata.name is required", path)
	}
	return &m, nil
}

// LoadAll loads every edition under root (e.g. the repo's editions/ folder).
func LoadAll(root string) (map[string]*Manifest, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("read editions dir: %w", err)
	}
	out := map[string]*Manifest{}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		m, err := Load(filepath.Join(root, e.Name()))
		if err != nil {
			return nil, err
		}
		if m.Metadata.Name != e.Name() {
			return nil, fmt.Errorf("%s: metadata.name %q must match the directory name", e.Name(), m.Metadata.Name)
		}
		out[m.Metadata.Name] = m
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no editions found in %s", root)
	}
	return out, nil
}

// Validate checks a manifest against the modules the binary can actually serve.
// Unknown enabled modules are a hard failure: silently ignoring them would ship
// a "full" install that is quietly missing features.
func (m *Manifest) Validate(all []string) error {
	known := make(map[string]bool, len(all))
	for _, k := range all {
		known[k] = true
	}
	if !m.Spec.Modules.Enabled.All && len(m.Spec.Modules.Enabled.List) == 0 {
		return fmt.Errorf("edition %s: spec.modules.enabled is empty", m.Metadata.Name)
	}
	seen := map[string]bool{}
	for _, k := range m.Spec.Modules.Enabled.List {
		if !known[k] {
			return fmt.Errorf("edition %s: unknown module %q", m.Metadata.Name, k)
		}
		if seen[k] {
			return fmt.Errorf("edition %s: duplicate module %q", m.Metadata.Name, k)
		}
		seen[k] = true
	}
	// System and auth are not optional in any edition.
	for _, must := range []string{"auth", "system"} {
		if !m.Spec.Modules.Enabled.All && !seen[must] {
			return fmt.Errorf("edition %s: module %q is mandatory", m.Metadata.Name, must)
		}
	}
	for _, k := range m.Spec.Modules.Disabled {
		if seen[k] {
			return fmt.Errorf("edition %s: module %q is both enabled and disabled", m.Metadata.Name, k)
		}
	}
	return nil
}

// EnabledModules returns the manifest's module list, sorted for stable output.
// For the "*" wildcard every module in all is returned.
func (m *Manifest) EnabledModules(all []string) []string {
	var out []string
	if m.Spec.Modules.Enabled.All {
		out = append([]string(nil), all...)
	} else {
		out = append([]string(nil), m.Spec.Modules.Enabled.List...)
	}
	sort.Strings(out)
	return out
}

// Resolve returns the enabled module list for an edition id. An empty id falls
// back to fallback (usually the build-time edition). If the manifest tree is
// missing entirely (single-binary deployments) the caller keeps its env config.
func Resolve(root, id, fallback string, all []string) ([]string, *Manifest, error) {
	set, err := LoadAll(root)
	if err != nil {
		return nil, nil, err
	}
	if id == "" {
		id = fallback
	}
	m, ok := set[id]
	if !ok {
		names := make([]string, 0, len(set))
		for k := range set {
			names = append(names, k)
		}
		sort.Strings(names)
		return nil, nil, fmt.Errorf("unknown edition %q (available: %s)", id, strings.Join(names, ", "))
	}
	if err := m.Validate(all); err != nil {
		return nil, nil, err
	}
	return m.EnabledModules(all), m, nil
}
