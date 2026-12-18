local sdl = require("@infrared/sdl")

sdl.initVideo()

local window = sdl.createWindow("Infrared - 3D Freecam", 960, 540, sdl.windowFlags.RESIZABLE)

local windowID = window:id()
local renderer = window:createRenderer()

-- Cube geometry
local vertices = {
	{ -1, -1, -1 },
	{ 1, -1, -1 },
	{ 1, 1, -1 },
	{ -1, 1, -1 },
	{ -1, -1, 1 },
	{ 1, -1, 1 },
	{ 1, 1, 1 },
	{ -1, 1, 1 },
}

local edges = {
	{ 1, 2 },
	{ 2, 3 },
	{ 3, 4 },
	{ 4, 1 },
	{ 5, 6 },
	{ 6, 7 },
	{ 7, 8 },
	{ 8, 5 },
	{ 1, 5 },
	{ 2, 6 },
	{ 3, 7 },
	{ 4, 8 },
}

-- Camera
local camera = {
	position = { 0, 0, -6 },
	yaw = 0,
	pitch = 0,
	fov = 70,
	speed = 5,
	sensitivity = 0.003,
}

local looking = false

-- Camera-space transformation
local function worldToCamera(v)
	local dx = v[1] - camera.position[1]
	local dy = v[2] - camera.position[2]
	local dz = v[3] - camera.position[3]

	local cy = math.cos(camera.yaw)
	local sy = math.sin(camera.yaw)

	local x = dx * cy - dz * sy
	local z = dx * sy + dz * cy

	local cp = math.cos(camera.pitch)
	local sp = math.sin(camera.pitch)

	local y = dy * cp - z * sp
	z = dy * sp + z * cp

	return { x, y, z }
end

-- Perspective projection
local function project(v, width, height)
	if v[3] <= 0.1 then
		return nil
	end

	local focal = (height / 2) / math.tan(math.rad(camera.fov) / 2)

	local factor = focal / v[3]

	return width / 2 + v[1] * factor, height / 2 - v[2] * factor
end

-- SDL scancode indices
local SCANCODE = {
	A = 4,
	D = 7,
	E = 8,
	Q = 20,
	S = 22,
	W = 26,
	SPACE = 44,
	ESCAPE = 41,
	LCTRL = 224,
	LSHIFT = 225,
}

local function keyDown(state, key)
	return state[key + 1] == true
end

local running = true

local lastTime = sdl.ticksNS()

while running do
	local now = sdl.ticksNS()
	local dt = (now - lastTime) / 1000000000
	lastTime = now

	dt = math.min(dt, 0.05)

	-- Events
	for _, event in ipairs(sdl.pollEvents()) do
		if event.name == "quit" or (event.type == sdl.events.WINDOW_CLOSE_REQUESTED and event.windowID == windowID) then
			running = false
		elseif event.name == "mouseButton" then
			if event.button == 3 then
				looking = event.down
			end
		elseif event.name == "mouseMotion" then
			if looking then
				camera.yaw -= event.xrel * camera.sensitivity
				camera.pitch -= event.yrel * camera.sensitivity

				camera.pitch = math.clamp(camera.pitch, -1.55, 1.55)
			end
		elseif event.name == "keyboard" then
			if event.down and event.key == SCANCODE.ESCAPE then
				looking = false
			end
		end
	end

	-- Keyboard movement
	local keyboard = sdl.getKeyboardState()

	local speed = camera.speed

	if keyDown(keyboard, SCANCODE.LSHIFT) then
		speed *= 3
	end

	local forward = 0
	local right = 0
	local vertical = 0

	if keyDown(keyboard, SCANCODE.W) then
		forward += 1
	end
	if keyDown(keyboard, SCANCODE.S) then
		forward -= 1
	end
	if keyDown(keyboard, SCANCODE.D) then
		right += 1
	end
	if keyDown(keyboard, SCANCODE.A) then
		right -= 1
	end
	if keyDown(keyboard, SCANCODE.SPACE) then
		vertical += 1
	end
	if keyDown(keyboard, SCANCODE.LCTRL) then
		vertical -= 1
	end

	-- Normalize movement
	local magnitude = math.sqrt(forward * forward + right * right + vertical * vertical)

	if magnitude > 0 then
		forward /= magnitude
		right /= magnitude
		vertical /= magnitude
	end

	-- Apply camera movement
	local yaw = camera.yaw

	camera.position[1] += (math.sin(yaw) * forward + math.cos(yaw) * right) * speed * dt

	camera.position[3] += (math.cos(yaw) * forward - math.sin(yaw) * right) * speed * dt

	camera.position[2] += vertical * speed * dt

	-- Window dimensions
	local width, height = window:getSize()

	-- Transform vertices (cube stays stationary)
	local transformed = {}

	for i, vertex in ipairs(vertices) do
		transformed[i] = worldToCamera(vertex)
	end

	-- Clear
	renderer:setDrawColor(22, 24, 30, 255)
	renderer:clear()

	-- Project vertices
	local projected = {}

	for i, vertex in ipairs(transformed) do
		local x, y = project(vertex, width, height)

		if x then
			projected[i] = { x, y }
		end
	end

	-- Draw edges
	for _, edge in ipairs(edges) do
		local a = projected[edge[1]]
		local b = projected[edge[2]]

		if a and b then
			renderer:setDrawColor(80, 190, 255, 255)
			renderer:drawLine(a[1], a[2], b[1], b[2])
		end
	end

	renderer:present()
	sdl.delay(1)
end

renderer:destroy()
window:destroy()
sdl.quit()
