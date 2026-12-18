package main

import (
	"golang/libs"
	"os"

	"github.com/Leoj030/go-luau/vm"
)

func main() {
	v, err := vm.New()
	if err != nil {
		panic(err)
	}
	defer v.Close()

	filepath := os.Args[1]
	code, err := os.ReadFile(filepath)
	if err != nil {
		panic(err)
	}

	libs.InstallFsLib(v)
	libs.InstallWBLib(v)

	if err := v.Do(string(code)); err != nil {
		panic(err)
	}
}
