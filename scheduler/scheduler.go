package scheduler

import (
	"fmt"
	"math"
	"time"

	"github.com/Leoj030/go-luau/luau"
)

const bootstrap = `
local hostClock = __infrared_task_clock
local hostWait = __infrared_task_wait
local WAIT = {}
local FRAME_SECONDS = 1 / 60

local task = {}
local queue = {}
local cancelled = {}
local scheduled = {}
local failures = {}
local sequence = 0

local function now()
	return hostClock()
end

local function pack(...)
	return { n = select("#", ...), ... }
end

local function enqueue(thread, due, args, resumeWithElapsed, startedAt)
	sequence += 1
	table.insert(queue, {
		thread = thread,
		due = due,
		args = args,
		resumeWithElapsed = resumeWithElapsed,
		startedAt = startedAt,
		sequence = sequence,
	})
end

local function resumeThread(thread, args)
	local result = pack(coroutine.resume(thread, table.unpack(args, 1, args.n)))
	if not result[1] then
		scheduled[thread] = nil
		cancelled[thread] = nil
		table.insert(failures, tostring(result[2]))
		return
	end

	if coroutine.status(thread) == "dead" then
		scheduled[thread] = nil
		cancelled[thread] = nil
		return
	end

	if result[2] ~= WAIT then
		scheduled[thread] = nil
		cancelled[thread] = nil
		table.insert(failures, "scheduled coroutine yielded without using task.wait()")
		return
	end

	local delay = result[3]
	if type(delay) ~= "number" or delay ~= delay then
		delay = FRAME_SECONDS
	end

	local startedAt = result[4]
	if type(startedAt) ~= "number" then
		startedAt = now()
	end

	delay = math.max(delay, 0)
	enqueue(thread, startedAt + delay, { n = 0 }, true, startedAt)
end

local function makeThread(callback)
	if type(callback) ~= "function" then
		error("expected a function", 3)
	end
	local thread = coroutine.create(callback)
	scheduled[thread] = true
	return thread
end

function task.spawn(callback, ...)
	local thread = makeThread(callback)
	resumeThread(thread, pack(...))
	return thread
end

function task.defer(callback, ...)
	local thread = makeThread(callback)
	enqueue(thread, now(), pack(...), false)
	return thread
end

function task.delay(seconds, callback, ...)
	if type(seconds) ~= "number" or seconds ~= seconds
		or seconds == math.huge or seconds == -math.huge then
		error("delay must be a finite number", 2)
	end

	local thread = makeThread(callback)
	enqueue(thread, now() + math.max(seconds, 0), pack(...), false)
	return thread
end

function task.wait(seconds)
	local current = coroutine.running()
	if not scheduled[current] then
		error("task.wait() must be called from a scheduled coroutine", 2)
	end

	if seconds == nil then
		seconds = FRAME_SECONDS
	elseif type(seconds) ~= "number" or seconds ~= seconds
		or seconds == math.huge or seconds == -math.huge then
		error("wait duration must be a finite number", 2)
	end

	local startedAt = now()
	local delay = seconds
	if delay <= 0 then
		delay = FRAME_SECONDS
	end
	local resumedAt = coroutine.yield(WAIT, delay, startedAt)
	if type(resumedAt) == "number" then
		return resumedAt
	end
	return math.max(0, now() - startedAt)
end

function task.cancel(thread)
	if type(thread) ~= "thread" then
		error("expected a coroutine thread", 2)
	end
	if scheduled[thread] and coroutine.status(thread) ~= "dead" then
		cancelled[thread] = true
	end
end

local function nextEntry()
	local selected = 1
	for index = 2, #queue do
		local candidate = queue[index]
		local current = queue[selected]
		if candidate.due < current.due
			or (candidate.due == current.due and candidate.sequence < current.sequence) then
			selected = index
		end
	end
	return table.remove(queue, selected)
end

function __infrared_task_run(main, ...)
	if type(main) ~= "function" then
		error("task runner expected a function", 2)
	end

	failures = {}
	task.spawn(main, ...)

	while #queue > 0 do
		local entry = nextEntry()
		if cancelled[entry.thread] then
			cancelled[entry.thread] = nil
			scheduled[entry.thread] = nil
			continue
		end

		local remaining = entry.due - now()
		if remaining > 0 then
			hostWait(remaining)
		end

		if cancelled[entry.thread] then
			cancelled[entry.thread] = nil
			scheduled[entry.thread] = nil
		elseif entry.resumeWithElapsed then
			local elapsed = math.max(0, now() - entry.startedAt)
			resumeThread(entry.thread, pack(elapsed))
		else
			resumeThread(entry.thread, entry.args)
		end
	end

	if #failures > 0 then
		error("task scheduler: " .. table.concat(failures, string.char(10)), 0)
	end
end

_G.task = task
`

// Install adds the global task API and the @infrared/task module to a Luau
// state. Call it after require has been installed.
const eventPumpInterval = 8 * time.Millisecond

func Install(state *luau.State) error {
	return InstallWithEventPump(state, nil)
}

// InstallWithEventPump installs the task library and invokes eventPump while
// the scheduler is waiting for delayed work. The callback always runs on the
// goroutine that owns the Luau state.
func InstallWithEventPump(state *luau.State, eventPump func() error) error {
	if state == nil {
		return fmt.Errorf("scheduler: nil Luau state")
	}

	startedAt := time.Now()
	if err := state.Register("__infrared_task_clock", func(L *luau.State) (int, error) {
		if err := L.Push(time.Since(startedAt).Seconds()); err != nil {
			return 0, err
		}
		return 1, nil
	}); err != nil {
		return fmt.Errorf("scheduler: register clock: %w", err)
	}

	if err := state.Register("__infrared_task_wait", func(L *luau.State) (int, error) {
		value, err := L.Get(1)
		if err != nil {
			return 0, err
		}
		seconds, ok := value.(float64)
		if !ok || math.IsNaN(seconds) || seconds < 0 {
			return 0, fmt.Errorf("scheduler: invalid wait duration")
		}
		maxSeconds := float64(math.MaxInt64) / float64(time.Second)
		if seconds >= maxSeconds {
			return 0, fmt.Errorf("scheduler: wait duration is too large")
		}
		if seconds == 0 {
			return 0, nil
		}

		wait := time.Duration(seconds * float64(time.Second))
		if eventPump == nil {
			time.Sleep(wait)
			return 0, nil
		}

		deadline := time.Now().Add(wait)
		for {
			if err := eventPump(); err != nil {
				return 0, fmt.Errorf("scheduler: event pump failed: %w", err)
			}

			remaining := time.Until(deadline)
			if remaining <= 0 {
				break
			}
			if remaining > eventPumpInterval {
				remaining = eventPumpInterval
			}
			time.Sleep(remaining)
		}
		return 0, nil
	}); err != nil {
		return fmt.Errorf("scheduler: register event wait: %w", err)
	}

	if err := state.DoString(bootstrap); err != nil {
		return fmt.Errorf("scheduler: initialize task runtime: %w", err)
	}
	if err := state.PushGlobal("task"); err != nil {
		return fmt.Errorf("scheduler: push task module: %w", err)
	}
	if err := state.RegisterModuleTable("@infrared/task"); err != nil {
		return fmt.Errorf("scheduler: register task module: %w", err)
	}

	if err := state.SetGlobal("__infrared_task_clock", nil); err != nil {
		return fmt.Errorf("scheduler: hide internal clock: %w", err)
	}
	if err := state.SetGlobal("__infrared_task_wait", nil); err != nil {
		return fmt.Errorf("scheduler: hide internal event wait: %w", err)
	}
	return nil
}

// WrapSource runs an entry point inside a scheduler-managed coroutine. This
// makes task.wait() work at top level as well as inside task.spawn callbacks.
func WrapSource(source string) string {
	return "local function __infrared_main(...)\n" +
		source + "\n" +
		"end\n" +
		"return __infrared_task_run(__infrared_main)\n"
}
