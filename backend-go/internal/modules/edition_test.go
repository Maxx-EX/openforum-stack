package modules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/openforum/openforum/backend-go/internal/config"
)

func repoEditionsDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs("../../../editions")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("editions dir not present: %v", err)
	}
	return dir
}

func TestLoadAllEditionsAreValid(t *testing.T) {
	set, err := LoadAll(repoEditionsDir(t))
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	if len(set) < 6 {
		t.Fatalf("expected at least 6 editions, got %d", len(set))
	}
	for name, m := range set {
		if err := m.Validate(config.AllModules); err != nil {
			t.Errorf("edition %s invalid: %v", name, err)
		}
		if len(m.EnabledModules(config.AllModules)) == 0 {
			t.Errorf("edition %s has no modules", name)
		}
	}
}

func TestEditionModuleCountsGrow(t *testing.T) {
	set, err := LoadAll(repoEditionsDir(t))
	if err != nil {
		t.Fatal(err)
	}
	order := []string{"lite", "standard", "pro", "full"}
	prev := -1
	for _, name := range order {
		m, ok := set[name]
		if !ok {
			t.Fatalf("missing edition %s", name)
		}
		n := len(m.EnabledModules(config.AllModules))
		if n < prev {
			t.Errorf("edition %s enables %d modules, fewer than the previous tier (%d)", name, n, prev)
		}
		prev = n
	}
}

func TestValidateRejectsUnknownModule(t *testing.T) {
	m := &Manifest{}
	m.Metadata.Name = "bogus"
	m.Spec.Modules.Enabled = ModuleSet{List: []string{"auth", "system", "telepathy"}}
	if err := m.Validate(config.AllModules); err == nil {
		t.Fatal("expected unknown module to be rejected")
	}
}

func TestValidateRejectsConflict(t *testing.T) {
	m := &Manifest{}
	m.Metadata.Name = "bogus"
	m.Spec.Modules.Enabled = ModuleSet{List: []string{"auth", "system", "forum"}}
	m.Spec.Modules.Disabled = []string{"forum"}
	if err := m.Validate(config.AllModules); err == nil {
		t.Fatal("expected enabled+disabled overlap to be rejected")
	}
}

func TestResolveUnknownEditionListsChoices(t *testing.T) {
	_, _, err := Resolve(repoEditionsDir(t), "ultra", "standard", config.AllModules)
	if err == nil {
		t.Fatal("expected unknown edition error")
	}
	if got := err.Error(); !contains(got, "lite") || !contains(got, "available") {
		t.Fatalf("error should list available editions, got %q", got)
	}
}

func TestResolveFallback(t *testing.T) {
	mods, m, err := Resolve(repoEditionsDir(t), "", "pro", config.AllModules)
	if err != nil {
		t.Fatal(err)
	}
	if m.Name() != "pro" || len(mods) == 0 {
		t.Fatalf("unexpected resolve result: %v %v", m.Name(), mods)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
