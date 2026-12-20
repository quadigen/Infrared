package libs

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Leoj030/go-luau/vm"
)

const ffiBenchmarkBatch = 1024

func BenchmarkFFIHotCalls(b *testing.B) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		b.Skip("clang is required for FFI benchmarks")
	}

	dir := b.TempDir()
	header := `#pragma once
typedef struct Vec2 { float x; float y; } Vec2;
typedef struct Color { unsigned char r, g, b, a; } Color;
float addf(float a, float b);
void drawCircleV(Vec2 center, float radius, Color color);
`
	source := `#include "fixture.h"
static volatile unsigned long drawCount;
float addf(float a, float b) { return a + b; }
void drawCircleV(Vec2 center, float radius, Color color) {
	drawCount += (unsigned long)(center.x + center.y + radius + color.r);
}
`
	headerPath := filepath.Join(dir, "fixture.h")
	sourcePath := filepath.Join(dir, "fixture.c")
	libraryPath := filepath.Join(dir, "libfixture.so")
	if err := os.WriteFile(headerPath, []byte(header), 0644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(sourcePath, []byte(source), 0644); err != nil {
		b.Fatal(err)
	}
	build := exec.Command(clang, "-shared", "-fPIC", "-O2", "-o", libraryPath, sourcePath, "-I", dir)
	if output, err := build.CombinedOutput(); err != nil {
		b.Fatalf("build C fixture: %v\n%s", err, output)
	}

	v, err := vm.New()
	if err != nil {
		b.Fatal(err)
	}
	defer v.Close()
	if err := v.Set("require", func(name string) any {
		if name == "@infrared/ffi" {
			return FFILib(v)
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	setup := fmt.Sprintf(`
local ffi = require("@infrared/ffi")
native = ffi.loadLib(%q, {
	headers = {"fixture.h"},
	includeDirs = {%q},
})
center = {x = 1.25, y = 2.5}
color = {r = 255, g = 128, b = 64, a = 255}
centerPacked = native.packStruct("Vec2", center)
colorPacked = native.packStruct("Color", color)
`, libraryPath, dir)
	if err := v.Do(setup); err != nil {
		b.Fatalf("setup FFI benchmark: %v", err)
	}

	cases := []struct {
		name   string
		script string
	}{
		{
			name: "ScalarFloatReturn",
			script: `return function(count)
for i = 1, count do
	native.addf(1.25, 2.5)
end
end`,
		},
		{
			name: "RaylibDrawCircleVShape",
			script: `return function(count)
for i = 1, count do
	native.drawCircleV(center, 3.0, color)
end
end`,
		},
		{
			name: "RaylibDrawCircleVPackedStructs",
			script: `return function(count)
for i = 1, count do
	native.drawCircleV(centerPacked, 3.0, colorPacked)
end
end`,
		},
	}

	for _, benchmark := range cases {
		b.Run(benchmark.name, func(b *testing.B) {
			values, err := v.Eval(benchmark.script)
			if err != nil {
				b.Fatal(err)
			}
			runner := values[0]
			defer runner.Release()

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				results, callErr := runner.Call(ffiBenchmarkBatch)
				if callErr != nil {
					b.Fatal(callErr)
				}
				for _, result := range results {
					result.Release()
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*ffiBenchmarkBatch), "ns/call")
		})
	}

	if err := v.Do("native.close()"); err != nil {
		b.Fatal(err)
	}
}
