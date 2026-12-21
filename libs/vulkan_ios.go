//go:build ios

package libs

import "errors"

var errVulkanUnavailable = errors.New("Vulkan is unavailable on iOS; use Metal through an app-native renderer")

type Vulkan struct {
	QueueFlags          map[string]uint32
	BufferUsage         map[string]uint32
	MemoryProperties    map[string]uint32
	DeviceTypes         map[string]uint32
	CommandBufferLevels map[string]uint32
	CommandBufferUsage  map[string]uint32
	CommandPoolFlags    map[string]uint32
}

type VulkanInstance struct{}
type VulkanPhysicalDevice struct{}
type VulkanDevice struct{}
type VulkanQueue struct{}
type VulkanBuffer struct{}
type VulkanCommandPool struct{}
type VulkanCommandBuffer struct{}
type VulkanFence struct{}

func VulkanLib() *Vulkan {
	return &Vulkan{
		QueueFlags:          map[string]uint32{},
		BufferUsage:         map[string]uint32{},
		MemoryProperties:    map[string]uint32{},
		DeviceTypes:         map[string]uint32{},
		CommandBufferLevels: map[string]uint32{},
		CommandBufferUsage:  map[string]uint32{},
		CommandPoolFlags:    map[string]uint32{},
	}
}

func (Vulkan) Init() error {
	return errVulkanUnavailable
}

func (Vulkan) IsInitialized() bool {
	return false
}

func (Vulkan) IsAvailable() bool {
	return false
}

func (Vulkan) CreateInstance(applicationName, engineName string, apiVersion uint32, extensions, layers []string) (*VulkanInstance, error) {
	return nil, errVulkanUnavailable
}
