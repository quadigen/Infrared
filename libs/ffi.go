package libs

import (
	"golang/logger"

	"github.com/Leoj030/go-luau/vm"
	"github.com/go-webgpu/goffi/ffi"
)

type FFILibrary struct {
	Name   string
	Path   string
	Loaded bool
}

func InstallFFILib(v *vm.VM) {
	err := v.Set("ffi", map[string]any{
		"loadLib": func(path string) map[string]any {
			loaded := false

			handle, err := ffi.LoadLibrary(path)
			if err != nil {
				logger.Log("LoadLibrary error: " + err.Error())
				return nil
			}
			defer ffi.FreeLibrary(handle)

			loaded = true

			lib := FFILibrary{
				Name:   path,
				Path:   path,
				Loaded: loaded,
			}

			return map[string]any{
				"Name":   lib.Name,
				"Path":   lib.Path,
				"Loaded": lib.Loaded,
			}
		},
	})

	if err != nil {
		panic(err)
	}
}
