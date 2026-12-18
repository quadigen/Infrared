local embedded = require("@infrared/embed")

local greeting = embedded.readText("message.txt")
print(greeting)

print("Arguments:")
for index, value in ipairs(arg) do
    print(index, value)
end

print("Embedded files:")
for _, name in ipairs(embedded.listDir(".")) do
    print(name)
end
