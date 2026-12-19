package scheduler

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/Leoj030/go-luau/luau"
)

func newTestState(t *testing.T) *luau.State {
	return newTestStateWithPump(t, nil)
}

func newTestStateWithPump(t *testing.T, eventPump func() error) *luau.State {
	t.Helper()

	state, err := luau.NewState()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(state.Close)

	if err := state.OpenRequire(luau.FSRequirer(fstest.MapFS{})); err != nil {
		t.Fatal(err)
	}
	if err := InstallWithEventPump(state, eventPump); err != nil {
		t.Fatal(err)
	}
	return state
}

func runScheduled(t *testing.T, state *luau.State, source string) error {
	t.Helper()

	bytecode, err := luau.Compile(WrapSource(source))
	if err != nil {
		t.Fatalf("compile scheduled source: %v", err)
	}
	if err := state.Load(bytecode, "=scheduler-test"); err != nil {
		t.Fatalf("load scheduled source: %v", err)
	}
	_, err = state.Call()
	return err
}

func TestTaskSchedulerRunsSpawnWaitDeferAndDelay(t *testing.T) {
	state := newTestState(t)

	source := `
local taskModule = require("@infrared/task")
assert(taskModule == task)

local order = {}
local spawned = task.spawn(function(label)
	table.insert(order, label .. ":start")
	local elapsed = task.wait(0.01)
	assert(type(elapsed) == "number" and elapsed >= 0.009)
	table.insert(order, label .. ":end")
end, "spawn")

assert(type(spawned) == "thread")
assert(order[1] == "spawn:start")

task.defer(function()
	table.insert(order, "defer")
end)

local cancelled = task.defer(function()
	error("cancelled task must not execute")
end)
task.cancel(cancelled)

task.delay(0.015, function()
	table.insert(order, "delay")
end)

local mainElapsed = task.wait(0.005)
assert(type(mainElapsed) == "number" and mainElapsed >= 0.004)
table.insert(order, "main-resumed")
task.wait(0.02)

assert(#order == 5, "unexpected task count: " .. tostring(#order))
assert(order[1] == "spawn:start")
assert(order[2] == "defer")
assert(order[3] == "main-resumed")
assert(order[4] == "spawn:end")
assert(order[5] == "delay")
`

	if err := runScheduled(t, state, source); err != nil {
		t.Fatalf("scheduled script failed: %v", err)
	}
}

func TestTaskWaitDefaultsToOneFrame(t *testing.T) {
	state := newTestState(t)

	source := `
local elapsed = task.wait()
assert(type(elapsed) == "number")
assert(elapsed >= 0.01, "default task.wait should yield for approximately one frame")

local zeroWait = task.wait(0)
assert(zeroWait >= 0.01, "task.wait(0) should yield until the next scheduler tick")
`
	if err := runScheduled(t, state, source); err != nil {
		t.Fatalf("scheduled script failed: %v", err)
	}
}

func TestTaskSchedulerReportsSpawnedTaskErrors(t *testing.T) {
	state := newTestState(t)

	err := runScheduled(t, state, `
task.spawn(function()
	error("spawned task failure")
end)
`)
	if err == nil {
		t.Fatal("expected spawned task error to fail the scheduler")
	}
	if !strings.Contains(err.Error(), "spawned task failure") {
		t.Fatalf("scheduler error = %q, want spawned task failure", err)
	}
}

func TestTaskWaitRejectsCallsOutsideScheduler(t *testing.T) {
	state := newTestState(t)

	err := state.DoString("task.wait()")
	if err == nil {
		t.Fatal("expected task.wait outside the scheduler to fail")
	}
	if !strings.Contains(err.Error(), "scheduled coroutine") {
		t.Fatalf("error = %q, want scheduled coroutine guidance", err)
	}
}

func TestEventPumpRunsDuringTaskWait(t *testing.T) {
	var pumpCalls atomic.Int32
	state := newTestStateWithPump(t, func() error {
		pumpCalls.Add(1)
		return nil
	})

	if err := runScheduled(t, state, "task.wait(0.04)"); err != nil {
		t.Fatalf("scheduled script failed: %v", err)
	}
	if calls := pumpCalls.Load(); calls < 3 {
		t.Fatalf("event pump called %d times during wait, want at least 3", calls)
	}
}

func TestEventPumpErrorsReachTheScript(t *testing.T) {
	state := newTestStateWithPump(t, func() error {
		return errors.New("test event pump failure")
	})

	err := runScheduled(t, state, "task.wait(0.02)")
	if err == nil {
		t.Fatal("expected event pump failure to stop the scheduled script")
	}
	if !strings.Contains(err.Error(), "test event pump failure") {
		t.Fatalf("scheduler error = %q, want event pump failure", err)
	}
}

func TestOptimizedSandboxedThreadUsesPrivateGlobals(t *testing.T) {
	state := newTestState(t)
	state.Sandbox()

	source := WrapSource(`
privateRuntimeGlobal = "thread-local"
local function calculate(value: number): number
	return math.floor(value * 7)
end
assert(calculate(6) == 42)
local elapsed = task.wait(0.002)
assert(type(elapsed) == "number" and elapsed >= 0)
`)
	bytecode, err := luau.Compile("--!optimize 2\n" + source)
	if err != nil {
		t.Fatalf("compile optimized source: %v", err)
	}

	thread, err := state.NewThread()
	if err != nil {
		t.Fatalf("create thread: %v", err)
	}
	defer thread.Close()
	thread.SandboxThread()

	if err := thread.Load(bytecode, "=optimized-sandbox-test"); err != nil {
		t.Fatalf("load optimized source: %v", err)
	}
	count, done, err := thread.ResumeN(0)
	if err != nil {
		t.Fatalf("run optimized source: %v", err)
	}
	if !done || count != 0 {
		t.Fatalf("resume = (results: %d, done: %v), want (0, true)", count, done)
	}

	sharedValue, err := state.GetGlobal("privateRuntimeGlobal")
	if err != nil {
		t.Fatalf("inspect shared globals: %v", err)
	}
	if sharedValue != nil {
		t.Fatalf("sandboxed thread leaked global into shared environment: %#v", sharedValue)
	}
}
