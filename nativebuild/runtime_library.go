package nativebuild

import (
	"debug/elf"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// stageRuntimeLibraryFiles copies runtime loader names (such as an ELF SONAME)
// beside the staged library. This matters when another imported shared library
// was linked against the SONAME rather than the linker's unversioned filename.
func stageRuntimeLibraryFiles(targetOS, sourcePath, outputDir, stagedPath string) ([]string, error) {
	if targetOS != "linux" && targetOS != "freebsd" {
		return nil, nil
	}

	file, err := elf.Open(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("inspect native ELF library %q: %w", sourcePath, err)
	}
	defer file.Close()

	names, err := file.DynString(elf.DT_SONAME)
	if err != nil {
		// A shared object without DT_SONAME is valid; its staged filename is
		// already the only name consumers can request.
		return nil, nil
	}

	stagedBase := filepath.Base(stagedPath)
	var runtimeFiles []string
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || filepath.Base(name) != name || name == stagedBase {
			continue
		}
		target := filepath.Join(outputDir, name)
		if _, statErr := os.Stat(target); statErr == nil {
			runtimeFiles = append(runtimeFiles, target)
			continue
		} else if !os.IsNotExist(statErr) {
			return nil, statErr
		}
		if err := copyFile(sourcePath, target); err != nil {
			return nil, fmt.Errorf("stage ELF SONAME %q: %w", name, err)
		}
		runtimeFiles = append(runtimeFiles, target)
	}
	return runtimeFiles, nil
}
