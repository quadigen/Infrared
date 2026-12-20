package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/Leoj030/go-luau/vm"
	"infrared/libs"
)

const (
	samples          = 5
	scalarIterations = 1_000_000
	drawIterations   = 500_000
	pureIterations   = 10_000_000
	entityCount      = 32_768
	entitySteps      = 16
)

func median(values []float64) float64 {
	copyValues := append([]float64(nil), values...)
	sort.Float64s(copyValues)
	return copyValues[len(copyValues)/2]
}

func run(function *vm.Value, iterations int) (float64, error) {
	measurements := make([]float64, samples)
	for sample := 0; sample < samples; sample++ {
		start := time.Now()
		results, err := function.Call(iterations)
		elapsed := time.Since(start)
		if err != nil {
			return 0, err
		}
		for _, result := range results {
			result.Release()
		}
		measurements[sample] = float64(elapsed.Nanoseconds()) / float64(iterations)
	}
	return median(measurements), nil
}

func runEntityUpdate(reset, update *vm.Value) (float64, float64, error) {
	measurements := make([]float64, samples)
	var checksum float64
	for sample := 0; sample < samples; sample++ {
		resetResults, err := reset.Call()
		if err != nil {
			return 0, 0, err
		}
		for _, result := range resetResults {
			result.Release()
		}

		start := time.Now()
		results, err := update.Call()
		elapsed := time.Since(start)
		if err != nil {
			return 0, 0, err
		}
		if len(results) != 1 {
			return 0, 0, fmt.Errorf("entity update returned %d values, expected one", len(results))
		}
		raw, err := results[0].Any()
		results[0].Release()
		if err != nil {
			return 0, 0, err
		}
		var ok bool
		checksum, ok = raw.(float64)
		if !ok {
			return 0, 0, fmt.Errorf("entity update returned %T, expected float64", raw)
		}
		measurements[sample] = float64(elapsed.Nanoseconds()) / float64(entityCount*entitySteps)
	}
	return median(measurements), checksum, nil
}

func callAndRelease(function *vm.Value) ([]*vm.Value, error) {
	results, err := function.Call()
	if err != nil {
		return nil, err
	}
	return results, nil
}

func readDrawCount(function *vm.Value) (float64, error) {
	results, err := callAndRelease(function)
	if err != nil {
		return 0, err
	}
	if len(results) != 1 {
		return 0, fmt.Errorf("getDrawCount returned %d values, expected one", len(results))
	}
	raw, err := results[0].Any()
	results[0].Release()
	if err != nil {
		return 0, err
	}
	count, ok := raw.(float64)
	if !ok {
		return 0, fmt.Errorf("getDrawCount returned %T, expected float64", raw)
	}
	return count, nil
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: infrared-bench <path-to-libfixture.so>")
		os.Exit(2)
	}
	libraryPath := os.Args[1]
	includeDir := filepath.Dir(libraryPath)

	vmOptions := []vm.Option{vm.WithNativeCodeGen(true)}
	if os.Getenv("INFRARED_BENCH_DISABLE_NCG") == "1" {
		vmOptions = nil
	}
	runtime, err := vm.New(vmOptions...)
	if err != nil {
		panic(err)
	}
	defer runtime.Close()

	if err := runtime.Set("require", func(name string) any {
		if name == "@infrared/ffi" {
			return libs.FFILib(runtime)
		}
		return nil
	}); err != nil {
		panic(err)
	}

	script := fmt.Sprintf(`
local ffi = require("@infrared/ffi")
native = ffi.loadLib(%q, {
	headers = {"bench.h"},
	includeDirs = {%q},
})
center = {x = 1.25, y = 2.5}
color = {r = 255, g = 128, b = 64, a = 255}
centerPacked = native.packStruct("Vec2", center)
colorPacked = native.packStruct("Color", color)

local entityCount = %d
local entitySteps = %d
local entities = {}
for i = 1, entityCount do
	local index = i - 1
	entities[i] = {
		x = (index %% 127) * 0.125,
		y = (index %% 113) * 0.25,
		vx = (index %% 17) * 0.001,
		vy = (index %% 19) * 0.001,
	}
end

return {
	scalar = function(count)
		local sum = 0.0
		for i = 1, count do
			sum += native.addf(1.25, 2.5)
		end
		return sum
	end,
	draw = function(count)
		for i = 1, count do
			native.drawCircleV(center, 3.0, color)
		end
	end,
	drawPacked = function(count)
		for i = 1, count do
			native.drawCircleV(centerPacked, 3.0, colorPacked)
		end
	end,
	drawBatch = function(count)
		native.drawCircleBatch(center, 3.0, color, count)
	end,
	reset = function()
		native.resetDrawCount()
	end,
	count = function()
		return native.getDrawCount()
	end,
	pure = function(count)
		local sum = 0.0
		for i = 1, count do
			sum += (i %% 7) * 0.25
		end
		return sum
	end,
	resetEntities = function()
		for i = 1, entityCount do
			local index = i - 1
			local entity = entities[i]
			entity.x = (index %% 127) * 0.125
			entity.y = (index %% 113) * 0.25
			entity.vx = (index %% 17) * 0.001
			entity.vy = (index %% 19) * 0.001
		end
	end,
	updateEntities = function()
		local checksum = 0.0
		for step = 1, entitySteps do
			for i = 1, entityCount do
				local entity = entities[i]
				entity.x += entity.vx
				entity.y += entity.vy
				entity.vx += 0.0001
				entity.vy -= 0.0001
				checksum += entity.x + entity.y
			end
		end
		return checksum
	end,
}
`, libraryPath, includeDir, entityCount, entitySteps)

	values, err := runtime.Eval(script)
	if err != nil {
		panic(err)
	}
	suite := values[0]
	defer suite.Release()

	codegenStats := runtime.NativeCodeGenStats()
	fmt.Printf("native_codegen enabled=%t compiled_functions=%d native_code_bytes=%d compile_time_ms=%.3f\n",
		runtime.NativeCodeGenEnabled(), codegenStats.FunctionsCompiled, codegenStats.NativeCodeBytes,
		float64(codegenStats.CompilationTimeNanoseconds)/1_000_000.0)

	getFunction := func(name string) *vm.Value {
		value, getErr := suite.Get(name)
		if getErr != nil {
			panic(getErr)
		}
		return value
	}
	scalar := getFunction("scalar")
	defer scalar.Release()
	draw := getFunction("draw")
	defer draw.Release()
	drawPacked := getFunction("drawPacked")
	defer drawPacked.Release()
	drawBatch := getFunction("drawBatch")
	defer drawBatch.Release()
	reset := getFunction("reset")
	defer reset.Release()
	count := getFunction("count")
	defer count.Release()
	pure := getFunction("pure")
	defer pure.Release()
	resetEntities := getFunction("resetEntities")
	defer resetEntities.Release()
	updateEntities := getFunction("updateEntities")
	defer updateEntities.Release()

	fmt.Println("runtime=Infrared")
	scalarNS, err := run(scalar, scalarIterations)
	if err != nil {
		panic(err)
	}
	fmt.Printf("scalar_addf median_ns_per_call=%.2f calls_per_ms=%.2f\n",
		scalarNS, 1_000_000.0/scalarNS)

	resetResults, err := callAndRelease(reset)
	if err != nil {
		panic(err)
	}
	for _, result := range resetResults {
		result.Release()
	}
	drawNS, err := run(draw, drawIterations)
	if err != nil {
		panic(err)
	}
	drawCount, err := readDrawCount(count)
	if err != nil || drawCount != float64(samples*drawIterations) {
		panic(fmt.Sprintf("individual draw verification failed: got %v (error: %v)", drawCount, err))
	}
	fmt.Printf("struct_drawCircleV median_ns_per_call=%.2f calls_per_ms=%.2f verified_calls=%.0f\n",
		drawNS, 1_000_000.0/drawNS, drawCount)

	resetResults, err = callAndRelease(reset)
	if err != nil {
		panic(err)
	}
	for _, result := range resetResults {
		result.Release()
	}
	packedNS, err := run(drawPacked, drawIterations)
	if err != nil {
		panic(err)
	}
	packedCount, err := readDrawCount(count)
	if err != nil || packedCount != float64(samples*drawIterations) {
		panic(fmt.Sprintf("packed draw verification failed: got %v (error: %v)", packedCount, err))
	}
	fmt.Printf("packed_struct_drawCircleV median_ns_per_call=%.2f calls_per_ms=%.2f verified_calls=%.0f\n",
		packedNS, 1_000_000.0/packedNS, packedCount)

	resetResults, err = callAndRelease(reset)
	if err != nil {
		panic(err)
	}
	for _, result := range resetResults {
		result.Release()
	}
	batchNS, err := run(drawBatch, drawIterations)
	if err != nil {
		panic(err)
	}
	batchCount, err := readDrawCount(count)
	if err != nil || batchCount != float64(samples*drawIterations) {
		panic(fmt.Sprintf("batched draw verification failed: got %v (error: %v)", batchCount, err))
	}
	fmt.Printf("batched_drawCircleV median_ns_per_item=%.2f items_per_ms=%.2f verified_items=%.0f\n",
		batchNS, 1_000_000.0/batchNS, batchCount)

	pureNS, err := run(pure, pureIterations)
	if err != nil {
		panic(err)
	}
	fmt.Printf("pure_loop median_ns_per_iteration=%.2f iterations_per_ms=%.2f\n",
		pureNS, 1_000_000.0/pureNS)

	entityNS, entityChecksum, err := runEntityUpdate(resetEntities, updateEntities)
	if err != nil {
		panic(err)
	}
	fmt.Printf("entity_update median_ns_per_entity_step=%.2f entity_steps_per_ms=%.2f checksum=%.1f\n",
		entityNS, 1_000_000.0/entityNS, entityChecksum)

	nativeLibrary, err := runtime.Get("native")
	if err == nil {
		closeFunction, getErr := nativeLibrary.Get("close")
		if getErr == nil {
			closeResults, callErr := closeFunction.Call()
			for _, result := range closeResults {
				result.Release()
			}
			if callErr != nil {
				panic(callErr)
			}
			closeFunction.Release()
		}
		nativeLibrary.Release()
	}
}
