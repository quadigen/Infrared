local ffi = require("@infrared/ffi")

ffi import libc from "libc.so.6" {
    headers = {"string.h", "stdlib.h", "stdio.h"},
    rawCStringReturns = {"strdup"},
}

print("strlen:", libc.strlen("Hello from Infrared"))
print("abs:", libc.abs(-42))

libc.printf("%s %d %.1f\n", "Infrared:", ffi.int32(42), 3.5)

local buffer = libc.malloc(32)
libc.strcpy(buffer, "native memory")
print(ffi.toString(buffer))
libc.free(buffer)
ffi.releasePointer(buffer)

local duplicate = libc.strdup("allocated string")
print(ffi.toString(duplicate))
libc.free(duplicate)
ffi.releasePointer(duplicate)

libc.close()
