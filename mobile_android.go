//go:build android && cgo

package main

/*
#include <stdlib.h>

const char* infrared_get_utf(void* env, void* value);
void infrared_release_utf(void* env, void* value, const char* chars);
void* infrared_new_string(void* env, const char* value);
*/
import "C"

import "unsafe"

//export Java_com_quadigen_infrared_MainActivity_nativeRun
func Java_com_quadigen_infrared_MainActivity_nativeRun(env unsafe.Pointer, _ unsafe.Pointer, scriptPath unsafe.Pointer) (result unsafe.Pointer) {
	chars := C.infrared_get_utf(env, scriptPath)
	if chars == nil {
		return androidJString(env, "Infrared: script path is empty")
	}
	path := C.GoString(chars)
	C.infrared_release_utf(env, scriptPath, chars)
	return androidJString(env, runMobileScriptFile(path))
}

func androidJString(env unsafe.Pointer, value string) unsafe.Pointer {
	encoded := C.CString(value)
	defer C.free(unsafe.Pointer(encoded))
	return C.infrared_new_string(env, encoded)
}
