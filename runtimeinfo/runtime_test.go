package runtimeinfo

import "testing"

func TestGlobalsMatchesRuntimeSpecification(t *testing.T) {
	runtime, luau := Globals("1.2.3-beta.1+build.5")
	if runtime["name"] != "infrared" {
		t.Fatalf("runtime name = %#v", runtime["name"])
	}
	version := runtime["version"].(map[string]any)
	if version["display"] != "1.2.3-beta.1+build.5" {
		t.Fatalf("display = %#v", version["display"])
	}
	semantic := version["semantic"].(map[string]any)
	if semantic["major"] != 1 || semantic["minor"] != 2 || semantic["patch"] != 3 ||
		semantic["prerelease"] != "beta.1" || semantic["build"] != "build.5" {
		t.Fatalf("semantic = %#v", semantic)
	}
	luauVersion := luau["version"].(map[string]any)
	if luauVersion["display"] != LuauVersionDisplay || luauVersion["major"] != 0 || luauVersion["minor"] != 748 {
		t.Fatalf("Luau version = %#v", luauVersion)
	}
}

func TestInvalidSemanticVersionStaysDisplayOnly(t *testing.T) {
	for _, invalid := range []string{"01.2.3", "1.2.3-01", "1.2.3+bad value", "1.2.3-"} {
		runtime, _ := Globals(invalid)
		version := runtime["version"].(map[string]any)
		if _, exists := version["semantic"]; exists {
			t.Fatalf("invalid SemVer %q unexpectedly exposed semantic fields", invalid)
		}
	}
}
