local sdl = require("@infrared/sdl")
local skia = require("@infrared/skia")

sdl.initVideo()

local window = sdl.createWindow("Infrared + Skia", 960, 540, sdl.windowFlags.RESIZABLE)

local windowID = window:id()
local renderer = window:createRenderer()
local canvas = skia.newCanvas(960, 540)

local running = true
while running do
	for _, event in sdl.pollEvents() do
		if event.name == "quit" or (event.type == sdl.events.WINDOW_CLOSE_REQUESTED and event.windowID == windowID) then
			running = false
		end
	end

	canvas:clear(24, 26, 32, 255)
	canvas:drawRect(40, 40, 220, 120, 230, 70, 85, 255)
	canvas:drawCircle(420, 180, math.random(180), math.random(180), 150, 240, 255)

	renderer:drawSkia(canvas)
	renderer:present()

	sdl.delay(16)
end

canvas:release()
renderer:destroy()
window:destroy()
sdl.quit()
