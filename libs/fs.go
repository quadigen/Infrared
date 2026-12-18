package libs

import (
	"os"

	"github.com/Leoj030/go-luau/vm"
)

func InstallFsLib(v *vm.VM) {
	err := v.Set("fs", map[string]any{
		"readFile": func(path string) string {
			data, err := os.ReadFile(path)
			if err != nil {
				panic(err)
			}
			return string(data)
		},

		"writeFile": func(path string, content string) {
			err := os.WriteFile(path, []byte(content), 0644)
			if err != nil {
				panic(err)
			}
		},

		"exists": func(path string) bool {
			_, err := os.Stat(path)
			return !os.IsNotExist(err)
		},

		"removeFile": func(path string) {
			err := os.Remove(path)
			if err != nil {
				panic(err)
			}
		},

		"createDir": func(path string) {
			err := os.Mkdir(path, 0755)
			if err != nil {
				panic(err)
			}
		},

		"removeDir": func(path string) {
			err := os.RemoveAll(path)
			if err != nil {
				panic(err)
			}
		},

		"listDir": func(path string) []string {
			entries, err := os.ReadDir(path)
			if err != nil {
				panic(err)
			}
			names := make([]string, len(entries))
			for i, entry := range entries {
				names[i] = entry.Name()
			}
			return names
		},
	})
	if err != nil {
		panic(err)
	}
}
