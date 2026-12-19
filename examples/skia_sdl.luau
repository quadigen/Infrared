local sdl = require("@infrared/sdl")
local skia = require("@infrared/skia")

sdl.initVideo()

local window = sdl.createWindow("Infrared + Skia", 960, 540, sdl.windowFlags.RESIZABLE)

local windowID = window:id()
local renderer = window:createRenderer()
local canvas = skia.newCanvas(960, 540)
local angle = 0

local shape = skia.newPath()
shape:moveTo(-80, -40)
shape:lineTo(80, -40)
shape:quadTo(100, 0, 80, 40)
shape:lineTo(-80, 40)
shape:close()

local running = true
while running do
	for _, event in sdl.pollEvents() do
		if event.name == "quit" or (event.type == sdl.events.WINDOW_CLOSE_REQUESTED and event.windowID == windowID) then
			running = false
		end
	end

	canvas:clear(20, 24, 34, 255)
	canvas:drawLinearGradientRect(0, 0, 960, 540, 0, 0, 960, 540,
		20, 34, 58, 255, 74, 34, 78, 255)
	canvas:drawShadowRoundedRect(72, 72, 240, 132, 18, 0, 8, 12, 0, 0, 0, 130)
	canvas:drawRoundedRect({left = 72, top = 72, right = 312, bottom = 204},
		18, 18, 45, 56, 78, 255)
	canvas:drawRectStroke(72, 72, 240, 132, 2, 120, 190, 255, 255)
	canvas:drawTextSize("Infrared + Skia", 100, 145, 24, 245, 248, 255, 255)

	canvas:save()
	canvas:translate(560, 260)
	canvas:rotate(angle)
	canvas:drawPath(shape, 90, 180, 255, 230)
	canvas:drawPathStroke(shape, 3, 230, 240, 255, 255)
	canvas:restore()
	angle += 0.75

	renderer:drawSkia(canvas)
	renderer:present()

	sdl.delay(16)
end

shape:release()
canvas:release()
renderer:destroy()
window:destroy()
sdl.quit()
