//go:build !linux || !amd64

package bundle

import "fmt"

func PackSelfContainedLinux(outputPath, runtimePath, sharedLibraryPath string) error {
	return fmt.Errorf("bundle: single-file native-library launcher is not implemented for this target")
}
