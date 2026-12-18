local ffi = require("@infrared/ffi")

ffi import libc from "libc.so.6" {
    headers = {"stdlib.h", "string.h"},
}

local values = libc.malloc(4 * 4)
ffi.writeInt32(values, 9, 0)
ffi.writeInt32(values, 2, 4)
ffi.writeInt32(values, 7, 8)
ffi.writeInt32(values, 1, 12)

libc.qsort(values, 4, 4, function(left, right)
    return ffi.readInt32(left) - ffi.readInt32(right)
end)

for index = 0, 3 do
    print(ffi.readInt32(values, index * 4))
end

libc.free(values)
ffi.releasePointer(values)
libc.close()
