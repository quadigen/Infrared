package nativebuild

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func DiscoverImports(root string) ([]Import, error) {
	var imports []Import
	byAlias := make(map[string]Import)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".infrared", "node_modules", "vendor", "dist":
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".lua" && ext != ".luau" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		found, err := ParseImports(string(data))
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		for _, item := range found {
			if previous, exists := byAlias[item.Alias]; exists {
				if !sameSource(previous.Source, item.Source) {
					return fmt.Errorf("native alias %q refers to both %q and %q", item.Alias, previous.Source, item.Source)
				}
				continue
			}
			byAlias[item.Alias] = item
			imports = append(imports, item)
		}
		return nil
	})
	return imports, err
}
