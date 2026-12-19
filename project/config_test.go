package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitCreatesInfraredAndEmberProjectFiles(t *testing.T) {
	root := t.TempDir()
	if err := Init(root, "native-test"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{ManifestName, EmberManifestName, ".gitignore", filepath.Join("src", "main.luau")} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Fatalf("%s was not created: %v", name, err)
		}
	}
	config, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if config.Project.Name != "native-test" || config.Project.Entry != "src/main.luau" {
		t.Fatalf("project config = %#v", config.Project)
	}
	ember, err := os.ReadFile(filepath.Join(root, EmberManifestName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ember), "[target]") || !strings.Contains(string(ember), "environment = \"portable\"") {
		t.Fatalf("invalid Ember manifest:\n%s", ember)
	}
}
