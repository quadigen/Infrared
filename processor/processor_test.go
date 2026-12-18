package processor

import (
	"fmt"
	"math"
	"testing"
	"testing/fstest"

	"github.com/Leoj030/go-luau/vm"
)

type testVector struct {
	X float64 `luau:"x"`
	Y float64 `luau:"y"`
}

func (v *testVector) Add(other *testVector) *testVector {
	return &testVector{X: v.X + other.X, Y: v.Y + other.Y}
}

func (v *testVector) Magnitude() float64 {
	return math.Hypot(v.X, v.Y)
}

type testMathLibrary struct{}

func (testMathLibrary) NewVector(x, y float64) *testVector {
	return &testVector{X: x, Y: y}
}

func TestRegistryExposesGoObjectsAsUserdata(t *testing.T) {
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	registry := NewRegistry()
	if err := RegisterUserdataWithSpec[*testVector](registry, runtime, vm.TypeSpec{
		Name: "Vector",
		Meta: map[string]any{
			"__tostring": func(value *testVector) string {
				return fmt.Sprintf("Vector(%g,%g)", value.X, value.Y)
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("@infrared/math", &testMathLibrary{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.InstallWithRequire(runtime, fstest.MapFS{}); err != nil {
		t.Fatal(err)
	}

	script := `
local vectorLib = require("@infrared/math")
local vector = vectorLib.newVector(3, 4)

assert(vector:getX() == 3)
assert(vector:getY() == 4)
assert(math.abs(vector:magnitude() - 5) < 0.0001)
assert(tostring(vector) == "Vector(3,4)")

local other = vectorLib.newVector(1, 2)
local sum = vector:add(other)
assert(sum:getX() == 4)
assert(sum:getY() == 6)
assert(math.abs(sum:magnitude() - math.sqrt(52)) < 0.0001)

vector:setX(12)
assert(vector:getX() == 12)
`
	if err := runtime.Do(script); err != nil {
		t.Fatal(err)
	}
}

type testCallbackLibrary struct{}

func (testCallbackLibrary) Apply(value int, callback func(int) int) int {
	return callback(value)
}

type testAdder interface {
	Add(int) int
}

type luauAdder struct {
	value *vm.Value
}

func (a *luauAdder) Add(amount int) int {
	method, err := a.value.Get("add")
	if err != nil {
		panic(err)
	}
	defer method.Release()

	results, err := method.Call(amount)
	if err != nil {
		panic(err)
	}
	defer func() {
		for _, result := range results {
			result.Release()
		}
	}()

	if len(results) == 0 {
		panic("Luau adder returned no result")
	}
	var value int
	if err := results[0].Decode(&value); err != nil {
		panic(err)
	}
	return value
}

type testInterfaceLibrary struct{}

func (testInterfaceLibrary) Apply(adder testAdder, amount int) int {
	return adder.Add(amount)
}

func TestRegistryAdaptsLuauCallbacks(t *testing.T) {
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	registry := NewRegistry()
	if err := registry.Register("@infrared/callback", &testCallbackLibrary{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.InstallWithRequire(runtime, fstest.MapFS{}); err != nil {
		t.Fatal(err)
	}

	if err := runtime.Do(`
local callback = require("@infrared/callback")
assert(callback.apply(21, function(value)
	return value * 2
end) == 42)
`); err != nil {
		t.Fatal(err)
	}
}

func TestRegistryAdaptsLuauTablesToGoInterfaces(t *testing.T) {
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	registry := NewRegistry()
	if err := RegisterInterface[testAdder](registry, func(value *vm.Value) (testAdder, error) {
		return &luauAdder{value: value}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("@infrared/interface", &testInterfaceLibrary{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.InstallWithRequire(runtime, fstest.MapFS{}); err != nil {
		t.Fatal(err)
	}

	if err := runtime.Do(`
local library = require("@infrared/interface")
local adder = {
	add = function(value)
		return value + 100
	end,
}
assert(library.apply(adder, 23) == 123)
`); err != nil {
		t.Fatal(err)
	}
}

func TestRegistryRejectsDuplicateModule(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register("@infrared/test", &testMathLibrary{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("@INFRARED/TEST", &testMathLibrary{}); err == nil {
		t.Fatal("expected case-insensitive duplicate registration to fail")
	}
}

func TestExposeHonorsLuauFieldTags(t *testing.T) {
	type tagged struct {
		Public  string `luau:"visible"`
		Private string `luau:"-"`
	}

	exposed, err := Expose(&tagged{Public: "ok", Private: "hidden"})
	if err != nil {
		t.Fatal(err)
	}
	if exposed["visible"] != "ok" {
		t.Fatalf("visible field = %#v, want %q", exposed["visible"], "ok")
	}
	if _, exists := exposed["Private"]; exists {
		t.Fatal("field tagged as hidden was exposed")
	}
}
