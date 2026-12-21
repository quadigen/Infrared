package nativebuild

import (
	"strconv"
	"testing"
)

func TestCMakeBuildArgsUsesExplicitParallelism(t *testing.T) {
	args := cmakeBuildArgs("build", "Release")
	if len(args) != 6 {
		t.Fatalf("cmakeBuildArgs() returned %d arguments, want 6: %v", len(args), args)
	}
	if args[0] != "--build" || args[1] != "build" || args[2] != "--config" || args[3] != "Release" || args[4] != "--parallel" {
		t.Fatalf("cmakeBuildArgs() prefix = %v", args[:5])
	}
	workers, err := strconv.Atoi(args[5])
	if err != nil || workers < 1 {
		t.Fatalf("parallel worker count = %q, want a positive integer", args[5])
	}
}
