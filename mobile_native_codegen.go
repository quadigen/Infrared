//go:build (android || ios) && cgo

package main

import "runtime"

func mobileNativeCodeGenEnabled() bool {
	// iOS does not allow ordinary apps to generate and execute arbitrary JIT
	// pages. Android keeps the existing Luau native-code path.
	return runtime.GOOS != "ios"
}
