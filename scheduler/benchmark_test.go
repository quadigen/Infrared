package scheduler

import (
	"fmt"
	"testing"

	"github.com/Leoj030/go-luau/luau"
)

func BenchmarkLuauOptimizationLevels(b *testing.B) {
	for _, level := range []int{1, 2} {
		b.Run(fmt.Sprintf("optimize-%d", level), func(b *testing.B) {
			source := fmt.Sprintf(`--!optimize %d
local function checksum(count: number): number
	local total = 0
	for index = 1, count do
		total += (index * 31) %% 97
	end
	return total
end
return checksum(5000)
`, level)
			bytecode, err := luau.Compile(source)
			if err != nil {
				b.Fatalf("compile benchmark source: %v", err)
			}

			state, err := luau.NewState()
			if err != nil {
				b.Fatalf("create state: %v", err)
			}
			defer state.Close()

			thread, err := state.NewThread()
			if err != nil {
				b.Fatalf("create thread: %v", err)
			}
			defer thread.Close()

			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if i > 0 {
					if err := thread.Reset(); err != nil {
						b.Fatalf("reset thread: %v", err)
					}
				}
				if err := thread.Load(bytecode, "=luau-optimization-benchmark"); err != nil {
					b.Fatalf("load bytecode: %v", err)
				}
				if _, done, err := thread.ResumeN(0); err != nil || !done {
					b.Fatalf("run bytecode: done=%v, err=%v", done, err)
				}
			}
		})
	}
}
