local fs = require("@infrared/fs")

local path = ".infrared-processor-smoke.txt"

fs.writeFile(path, "Hello from a Go library")
assert(fs.exists(path))
assert(fs.readFile(path) == "Hello from a Go library")

local entries = fs.listDir(".")
assert(#entries > 0)

fs.removeFile(path)
print("Infrared Go processor is working")
