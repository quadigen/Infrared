//go:build !linux || !amd64

package main

import "fmt"

func findSkiaSharpLibrary(executablePath string) (string, error) {
	return "", fmt.Errorf("automatic SkiaSharp embedding is currently implemented for Linux x86-64 only")
}
