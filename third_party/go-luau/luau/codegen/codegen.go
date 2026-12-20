// Package codegen links Luau's native code generator into the go-luau build.
package codegen

/*
#cgo CPPFLAGS: -I${SRCDIR} -I${SRCDIR}/../include -I${SRCDIR}/../core
#cgo CXXFLAGS: -std=c++17
*/
import "C"
