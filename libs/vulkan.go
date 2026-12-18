package libs

import (
	"sync"
	"sync/atomic"

	"github.com/vulkan-go/vulkan"
)

var (
	vulkanInitOnce sync.Once
	vulkanInitErr  error
	vulkanReady    atomic.Bool
)

type Vulkan struct{}

func (Vulkan) Init() error {
	vulkanInitOnce.Do(func() {
		if err := vulkan.SetDefaultGetInstanceProcAddr(); err != nil {
			vulkanInitErr = err
			return
		}
		vulkanInitErr = vulkan.Init()
		vulkanReady.Store(vulkanInitErr == nil)
	})
	return vulkanInitErr
}

func (Vulkan) IsInitialized() bool {
	return vulkanReady.Load()
}
