//go:build !ios

package libs

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/vulkan-go/vulkan"
)

var (
	vulkanInitOnce sync.Once
	vulkanInitErr  error
	vulkanReady    atomic.Bool
)

type Vulkan struct {
	QueueFlags          map[string]uint32
	BufferUsage         map[string]uint32
	MemoryProperties    map[string]uint32
	DeviceTypes         map[string]uint32
	CommandBufferLevels map[string]uint32
	CommandBufferUsage  map[string]uint32
	CommandPoolFlags    map[string]uint32
}

func VulkanLib() *Vulkan {
	return &Vulkan{
		QueueFlags: map[string]uint32{
			"GRAPHICS":       uint32(vulkan.QueueGraphicsBit),
			"COMPUTE":        uint32(vulkan.QueueComputeBit),
			"TRANSFER":       uint32(vulkan.QueueTransferBit),
			"SPARSE_BINDING": uint32(vulkan.QueueSparseBindingBit),
		},
		BufferUsage: map[string]uint32{
			"TRANSFER_SRC":  uint32(vulkan.BufferUsageTransferSrcBit),
			"TRANSFER_DST":  uint32(vulkan.BufferUsageTransferDstBit),
			"UNIFORM_TEXEL": uint32(vulkan.BufferUsageUniformTexelBufferBit),
			"STORAGE_TEXEL": uint32(vulkan.BufferUsageStorageTexelBufferBit),
			"UNIFORM":       uint32(vulkan.BufferUsageUniformBufferBit),
			"STORAGE":       uint32(vulkan.BufferUsageStorageBufferBit),
			"INDEX":         uint32(vulkan.BufferUsageIndexBufferBit),
			"VERTEX":        uint32(vulkan.BufferUsageVertexBufferBit),
			"INDIRECT":      uint32(vulkan.BufferUsageIndirectBufferBit),
		},
		MemoryProperties: map[string]uint32{
			"DEVICE_LOCAL":     uint32(vulkan.MemoryPropertyDeviceLocalBit),
			"HOST_VISIBLE":     uint32(vulkan.MemoryPropertyHostVisibleBit),
			"HOST_COHERENT":    uint32(vulkan.MemoryPropertyHostCoherentBit),
			"HOST_CACHED":      uint32(vulkan.MemoryPropertyHostCachedBit),
			"LAZILY_ALLOCATED": uint32(vulkan.MemoryPropertyLazilyAllocatedBit),
		},
		DeviceTypes: map[string]uint32{
			"OTHER":          uint32(vulkan.PhysicalDeviceTypeOther),
			"INTEGRATED_GPU": uint32(vulkan.PhysicalDeviceTypeIntegratedGpu),
			"DISCRETE_GPU":   uint32(vulkan.PhysicalDeviceTypeDiscreteGpu),
			"VIRTUAL_GPU":    uint32(vulkan.PhysicalDeviceTypeVirtualGpu),
			"CPU":            uint32(vulkan.PhysicalDeviceTypeCpu),
		},
		CommandBufferLevels: map[string]uint32{
			"PRIMARY":   uint32(vulkan.CommandBufferLevelPrimary),
			"SECONDARY": uint32(vulkan.CommandBufferLevelSecondary),
		},
		CommandBufferUsage: map[string]uint32{
			"ONE_TIME_SUBMIT": uint32(vulkan.CommandBufferUsageOneTimeSubmitBit),
		},
		CommandPoolFlags: map[string]uint32{
			"TRANSIENT":            uint32(vulkan.CommandPoolCreateTransientBit),
			"RESET_COMMAND_BUFFER": uint32(vulkan.CommandPoolCreateResetCommandBufferBit),
		},
	}
}

func ensureVulkanInitialized() error {
	vulkanInitOnce.Do(func() {
		if err := vulkan.SetDefaultGetInstanceProcAddr(); err != nil {
			vulkanInitErr = fmt.Errorf("load Vulkan entry point: %w", err)
			return
		}
		if err := vulkan.Init(); err != nil {
			vulkanInitErr = fmt.Errorf("initialize Vulkan loader: %w", err)
			return
		}
		vulkanReady.Store(true)
	})
	return vulkanInitErr
}

func (Vulkan) Init() error {
	return ensureVulkanInitialized()
}

func (Vulkan) IsInitialized() bool {
	return vulkanReady.Load()
}

func (Vulkan) CreateInstance(applicationName, engineName string, apiVersion uint32, extensions, layers []string) (*VulkanInstance, error) {
	if err := ensureVulkanInitialized(); err != nil {
		return nil, err
	}
	if applicationName == "" {
		applicationName = "Infrared application"
	}
	if engineName == "" {
		engineName = "Infrared"
	}
	if apiVersion == 0 {
		apiVersion = vulkan.MakeVersion(1, 0, 0)
	}

	appInfo := vulkan.ApplicationInfo{
		SType:              vulkan.StructureTypeApplicationInfo,
		PApplicationName:   applicationName,
		ApplicationVersion: vulkan.MakeVersion(1, 0, 0),
		PEngineName:        engineName,
		EngineVersion:      vulkan.MakeVersion(1, 0, 0),
		ApiVersion:         apiVersion,
	}
	createInfo := vulkan.InstanceCreateInfo{
		SType:                   vulkan.StructureTypeInstanceCreateInfo,
		PApplicationInfo:        &appInfo,
		EnabledExtensionCount:   uint32(len(extensions)),
		PpEnabledExtensionNames: extensions,
		EnabledLayerCount:       uint32(len(layers)),
		PpEnabledLayerNames:     layers,
	}

	var handle vulkan.Instance
	result := vulkan.CreateInstance(&createInfo, nil, &handle)
	createInfo.Free()
	if result != vulkan.Success {
		return nil, vkResultError("create Vulkan instance", result)
	}
	if err := vulkan.InitInstance(handle); err != nil {
		vulkan.DestroyInstance(handle, nil)
		return nil, fmt.Errorf("load Vulkan instance functions: %w", err)
	}
	return &VulkanInstance{handle: handle}, nil
}

type VulkanInstance struct {
	mu        sync.RWMutex
	handle    vulkan.Instance
	devices   atomic.Int64
	destroyed bool
}

func (i *VulkanInstance) withInstance(fn func(vulkan.Instance) error) error {
	if i == nil {
		return fmt.Errorf("Vulkan instance is nil")
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	if i.destroyed || i.handle == nil {
		return fmt.Errorf("Vulkan instance has been destroyed")
	}
	return fn(i.handle)
}

func (i *VulkanInstance) EnumeratePhysicalDevices() ([]*VulkanPhysicalDevice, error) {
	var devices []*VulkanPhysicalDevice
	err := i.withInstance(func(instance vulkan.Instance) error {
		var count uint32
		if result := vulkan.EnumeratePhysicalDevices(instance, &count, nil); result != vulkan.Success && result != vulkan.Incomplete {
			return vkResultError("enumerate Vulkan physical devices", result)
		}
		if count == 0 {
			devices = []*VulkanPhysicalDevice{}
			return nil
		}
		handles := make([]vulkan.PhysicalDevice, count)
		result := vulkan.EnumeratePhysicalDevices(instance, &count, handles)
		if result != vulkan.Success && result != vulkan.Incomplete {
			return vkResultError("enumerate Vulkan physical devices", result)
		}
		if uint32(len(handles)) > count {
			handles = handles[:count]
		}
		devices = make([]*VulkanPhysicalDevice, 0, len(handles))
		for _, handle := range handles {
			devices = append(devices, &VulkanPhysicalDevice{instance: i, handle: handle})
		}
		return nil
	})
	return devices, err
}

func (i *VulkanInstance) Destroy() error {
	if i == nil {
		return nil
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.destroyed {
		return nil
	}
	if count := i.devices.Load(); count != 0 {
		return fmt.Errorf("cannot destroy Vulkan instance while %d logical device(s) are alive", count)
	}
	if i.handle != nil {
		vulkan.DestroyInstance(i.handle, nil)
		i.handle = nil
	}
	i.destroyed = true
	return nil
}

func (i *VulkanInstance) IsDestroyed() bool {
	if i == nil {
		return true
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.destroyed
}

type VulkanPhysicalDevice struct {
	instance *VulkanInstance
	handle   vulkan.PhysicalDevice
}

func (p *VulkanPhysicalDevice) withPhysicalDevice(fn func(vulkan.PhysicalDevice) error) error {
	if p == nil || p.instance == nil {
		return fmt.Errorf("Vulkan physical device is nil")
	}
	return p.instance.withInstance(func(vulkan.Instance) error {
		if p.handle == nil {
			return fmt.Errorf("Vulkan physical device is invalid")
		}
		return fn(p.handle)
	})
}

type VulkanDeviceProperties struct {
	Name          string
	APIVersion    uint32
	DriverVersion uint32
	VendorID      uint32
	DeviceID      uint32
	DeviceType    uint32
}

func (p *VulkanPhysicalDevice) Properties() (VulkanDeviceProperties, error) {
	var result VulkanDeviceProperties
	err := p.withPhysicalDevice(func(handle vulkan.PhysicalDevice) error {
		var properties vulkan.PhysicalDeviceProperties
		defer properties.Free()
		vulkan.GetPhysicalDeviceProperties(handle, &properties)
		properties.Deref()
		result = VulkanDeviceProperties{
			Name:          strings.TrimRight(string(properties.DeviceName[:]), "\x00"),
			APIVersion:    properties.ApiVersion,
			DriverVersion: properties.DriverVersion,
			VendorID:      properties.VendorID,
			DeviceID:      properties.DeviceID,
			DeviceType:    uint32(properties.DeviceType),
		}
		return nil
	})
	return result, err
}

type VulkanQueueFamily struct {
	Index              uint32
	Flags              uint32
	QueueCount         uint32
	TimestampValidBits uint32
	Graphics           bool
	Compute            bool
	Transfer           bool
}

func (p *VulkanPhysicalDevice) QueueFamilies() ([]VulkanQueueFamily, error) {
	families := make([]VulkanQueueFamily, 0)
	err := p.withPhysicalDevice(func(handle vulkan.PhysicalDevice) error {
		var count uint32
		vulkan.GetPhysicalDeviceQueueFamilyProperties(handle, &count, nil)
		if count == 0 {
			return nil
		}
		properties := make([]vulkan.QueueFamilyProperties, count)
		vulkan.GetPhysicalDeviceQueueFamilyProperties(handle, &count, properties)
		if uint32(len(properties)) > count {
			properties = properties[:count]
		}
		families = make([]VulkanQueueFamily, 0, len(properties))
		for index := range properties {
			properties[index].Deref()
			family := properties[index]
			families = append(families, VulkanQueueFamily{
				Index:              uint32(index),
				Flags:              uint32(family.QueueFlags),
				QueueCount:         family.QueueCount,
				TimestampValidBits: family.TimestampValidBits,
				Graphics:           family.QueueFlags&vulkan.QueueFlags(vulkan.QueueGraphicsBit) != 0,
				Compute:            family.QueueFlags&vulkan.QueueFlags(vulkan.QueueComputeBit) != 0,
				Transfer:           family.QueueFlags&vulkan.QueueFlags(vulkan.QueueTransferBit) != 0,
			})
		}
		return nil
	})
	return families, err
}

type VulkanMemoryType struct {
	Index         uint32
	PropertyFlags uint32
	HeapIndex     uint32
}

type VulkanMemoryHeap struct {
	Index uint32
	Size  uint64
	Flags uint32
}

func (p *VulkanPhysicalDevice) MemoryTypes() ([]VulkanMemoryType, error) {
	types := make([]VulkanMemoryType, 0)
	err := p.withPhysicalDevice(func(handle vulkan.PhysicalDevice) error {
		var properties vulkan.PhysicalDeviceMemoryProperties
		defer properties.Free()
		vulkan.GetPhysicalDeviceMemoryProperties(handle, &properties)
		properties.Deref()
		count := properties.MemoryTypeCount
		if count > uint32(len(properties.MemoryTypes)) {
			count = uint32(len(properties.MemoryTypes))
		}
		types = make([]VulkanMemoryType, 0, count)
		for index := uint32(0); index < count; index++ {
			memoryType := properties.MemoryTypes[index]
			memoryType.Deref()
			types = append(types, VulkanMemoryType{
				Index:         index,
				PropertyFlags: uint32(memoryType.PropertyFlags),
				HeapIndex:     memoryType.HeapIndex,
			})
		}
		return nil
	})
	return types, err
}

func (p *VulkanPhysicalDevice) MemoryHeaps() ([]VulkanMemoryHeap, error) {
	heaps := make([]VulkanMemoryHeap, 0)
	err := p.withPhysicalDevice(func(handle vulkan.PhysicalDevice) error {
		var properties vulkan.PhysicalDeviceMemoryProperties
		defer properties.Free()
		vulkan.GetPhysicalDeviceMemoryProperties(handle, &properties)
		properties.Deref()
		count := properties.MemoryHeapCount
		if count > uint32(len(properties.MemoryHeaps)) {
			count = uint32(len(properties.MemoryHeaps))
		}
		heaps = make([]VulkanMemoryHeap, 0, count)
		for index := uint32(0); index < count; index++ {
			heap := properties.MemoryHeaps[index]
			heap.Deref()
			heaps = append(heaps, VulkanMemoryHeap{
				Index: index,
				Size:  uint64(heap.Size),
				Flags: uint32(heap.Flags),
			})
		}
		return nil
	})
	return heaps, err
}

func (p *VulkanPhysicalDevice) DeviceExtensions() ([]string, error) {
	extensions := make([]string, 0)
	err := p.withPhysicalDevice(func(handle vulkan.PhysicalDevice) error {
		var count uint32
		result := vulkan.EnumerateDeviceExtensionProperties(handle, "", &count, nil)
		if result != vulkan.Success && result != vulkan.Incomplete {
			return vkResultError("enumerate Vulkan device extensions", result)
		}
		if count == 0 {
			return nil
		}
		properties := make([]vulkan.ExtensionProperties, count)
		result = vulkan.EnumerateDeviceExtensionProperties(handle, "", &count, properties)
		if result != vulkan.Success && result != vulkan.Incomplete {
			return vkResultError("enumerate Vulkan device extensions", result)
		}
		if uint32(len(properties)) > count {
			properties = properties[:count]
		}
		for index := range properties {
			properties[index].Deref()
			property := properties[index]
			extensions = append(extensions, strings.TrimRight(string(property.ExtensionName[:]), "\x00"))
		}
		return nil
	})
	return extensions, err
}

func (p *VulkanPhysicalDevice) CreateDevice(queueFamilyIndex, queueCount uint32, priority float32, extensions []string) (*VulkanDevice, error) {
	if queueCount == 0 {
		return nil, fmt.Errorf("Vulkan queue count must be greater than zero")
	}
	if priority < 0 || priority > 1 {
		return nil, fmt.Errorf("Vulkan queue priority must be between 0 and 1")
	}
	if uint64(len(extensions)) > uint64(^uint32(0)) {
		return nil, fmt.Errorf("too many Vulkan device extensions")
	}
	if p == nil || p.instance == nil {
		return nil, fmt.Errorf("Vulkan physical device is nil")
	}

	var device *VulkanDevice
	err := p.instance.withInstance(func(vulkan.Instance) error {
		if p.handle == nil {
			return fmt.Errorf("Vulkan physical device is invalid")
		}
		var familyCount uint32
		vulkan.GetPhysicalDeviceQueueFamilyProperties(p.handle, &familyCount, nil)
		families := make([]vulkan.QueueFamilyProperties, familyCount)
		if familyCount > 0 {
			vulkan.GetPhysicalDeviceQueueFamilyProperties(p.handle, &familyCount, families)
			for index := range families {
				families[index].Deref()
			}
		}
		if queueFamilyIndex >= familyCount {
			return fmt.Errorf("Vulkan queue family index %d is out of range (count %d)", queueFamilyIndex, familyCount)
		}
		if queueCount > families[queueFamilyIndex].QueueCount {
			return fmt.Errorf("Vulkan queue count %d exceeds family capacity %d", queueCount, families[queueFamilyIndex].QueueCount)
		}

		priorities := make([]float32, queueCount)
		for index := range priorities {
			priorities[index] = priority
		}
		queueInfo := vulkan.DeviceQueueCreateInfo{
			SType:            vulkan.StructureTypeDeviceQueueCreateInfo,
			QueueFamilyIndex: queueFamilyIndex,
			QueueCount:       queueCount,
			PQueuePriorities: priorities,
		}
		createInfo := vulkan.DeviceCreateInfo{
			SType:                   vulkan.StructureTypeDeviceCreateInfo,
			QueueCreateInfoCount:    1,
			PQueueCreateInfos:       []vulkan.DeviceQueueCreateInfo{queueInfo},
			EnabledExtensionCount:   uint32(len(extensions)),
			PpEnabledExtensionNames: extensions,
		}
		var handle vulkan.Device
		result := vulkan.CreateDevice(p.handle, &createInfo, nil, &handle)
		createInfo.Free()
		if result != vulkan.Success {
			return vkResultError("create Vulkan logical device", result)
		}
		device = &VulkanDevice{
			handle:           handle,
			physical:         p,
			queueFamilyIndex: queueFamilyIndex,
			queueCount:       queueCount,
		}
		p.instance.devices.Add(1)
		return nil
	})
	return device, err
}

type VulkanDevice struct {
	mu               sync.RWMutex
	handle           vulkan.Device
	physical         *VulkanPhysicalDevice
	queueFamilyIndex uint32
	queueCount       uint32
	resources        atomic.Int64
	destroyed        bool
}

func (d *VulkanDevice) withDevice(fn func(vulkan.Device) error) error {
	if d == nil {
		return fmt.Errorf("Vulkan device is nil")
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.destroyed || d.handle == nil {
		return fmt.Errorf("Vulkan device has been destroyed")
	}
	return fn(d.handle)
}

func (d *VulkanDevice) WaitIdle() error {
	return d.withDevice(func(handle vulkan.Device) error {
		if result := vulkan.DeviceWaitIdle(handle); result != vulkan.Success {
			return vkResultError("wait for Vulkan device idle", result)
		}
		return nil
	})
}

func (d *VulkanDevice) GetQueue(queueFamilyIndex, queueIndex uint32) (*VulkanQueue, error) {
	var queue *VulkanQueue
	err := d.withDevice(func(handle vulkan.Device) error {
		if queueFamilyIndex != d.queueFamilyIndex {
			return fmt.Errorf("queue family %d was not enabled when this device was created", queueFamilyIndex)
		}
		if queueIndex >= d.queueCount {
			return fmt.Errorf("queue index %d is out of range (enabled count %d)", queueIndex, d.queueCount)
		}
		var queueHandle vulkan.Queue
		vulkan.GetDeviceQueue(handle, queueFamilyIndex, queueIndex, &queueHandle)
		if queueHandle == nil {
			return fmt.Errorf("Vulkan returned a null queue")
		}
		queue = &VulkanQueue{
			device:  d,
			handle:  queueHandle,
			family:  queueFamilyIndex,
			index:   queueIndex,
			pending: make(map[*VulkanCommandBuffer]struct{}),
		}
		return nil
	})
	return queue, err
}

func (d *VulkanDevice) CreateBuffer(size uint64, usage, memoryProperties uint32) (*VulkanBuffer, error) {
	if size == 0 {
		return nil, fmt.Errorf("Vulkan buffer size must be greater than zero")
	}
	if usage == 0 {
		return nil, fmt.Errorf("Vulkan buffer usage flags must not be zero")
	}
	var buffer *VulkanBuffer
	err := d.withDevice(func(handle vulkan.Device) error {
		createInfo := vulkan.BufferCreateInfo{
			SType:       vulkan.StructureTypeBufferCreateInfo,
			Size:        vulkan.DeviceSize(size),
			Usage:       vulkan.BufferUsageFlags(usage),
			SharingMode: vulkan.SharingModeExclusive,
		}
		var bufferHandle vulkan.Buffer
		result := vulkan.CreateBuffer(handle, &createInfo, nil, &bufferHandle)
		createInfo.Free()
		if result != vulkan.Success {
			return vkResultError("create Vulkan buffer", result)
		}

		var requirements vulkan.MemoryRequirements
		defer requirements.Free()
		vulkan.GetBufferMemoryRequirements(handle, bufferHandle, &requirements)
		requirements.Deref()
		memoryTypeIndex, actualFlags, err := d.findMemoryType(uint32(requirements.MemoryTypeBits), memoryProperties)
		if err != nil {
			vulkan.DestroyBuffer(handle, bufferHandle, nil)
			return err
		}

		allocateInfo := vulkan.MemoryAllocateInfo{
			SType:           vulkan.StructureTypeMemoryAllocateInfo,
			AllocationSize:  requirements.Size,
			MemoryTypeIndex: memoryTypeIndex,
		}
		var memory vulkan.DeviceMemory
		result = vulkan.AllocateMemory(handle, &allocateInfo, nil, &memory)
		allocateInfo.Free()
		if result != vulkan.Success {
			vulkan.DestroyBuffer(handle, bufferHandle, nil)
			return vkResultError("allocate Vulkan buffer memory", result)
		}
		if result := vulkan.BindBufferMemory(handle, bufferHandle, memory, 0); result != vulkan.Success {
			vulkan.FreeMemory(handle, memory, nil)
			vulkan.DestroyBuffer(handle, bufferHandle, nil)
			return vkResultError("bind Vulkan buffer memory", result)
		}

		buffer = &VulkanBuffer{
			device:           d,
			handle:           bufferHandle,
			memory:           memory,
			size:             size,
			allocationSize:   uint64(requirements.Size),
			memoryProperties: actualFlags,
			usage:            usage,
		}
		d.resources.Add(1)
		return nil
	})
	return buffer, err
}

func (d *VulkanDevice) CreateHostBuffer(size uint64, usage uint32) (*VulkanBuffer, error) {
	required := uint32(vulkan.MemoryPropertyHostVisibleBit | vulkan.MemoryPropertyHostCoherentBit)
	return d.CreateBuffer(size, usage, required)
}

func (d *VulkanDevice) findMemoryType(typeBits, required uint32) (uint32, uint32, error) {
	if d.physical == nil {
		return 0, 0, fmt.Errorf("Vulkan device has no physical-device reference")
	}
	var selected, selectedFlags uint32
	found := false
	err := d.physical.withPhysicalDevice(func(handle vulkan.PhysicalDevice) error {
		var properties vulkan.PhysicalDeviceMemoryProperties
		defer properties.Free()
		vulkan.GetPhysicalDeviceMemoryProperties(handle, &properties)
		properties.Deref()
		count := properties.MemoryTypeCount
		if count > uint32(len(properties.MemoryTypes)) {
			count = uint32(len(properties.MemoryTypes))
		}
		for index := uint32(0); index < count; index++ {
			if typeBits&(uint32(1)<<index) == 0 {
				continue
			}
			memoryType := properties.MemoryTypes[index]
			memoryType.Deref()
			flags := uint32(memoryType.PropertyFlags)
			if flags&required == required {
				selected = index
				selectedFlags = flags
				found = true
				break
			}
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	if !found {
		return 0, 0, fmt.Errorf("no compatible Vulkan memory type (type bits 0x%x, required flags 0x%x)", typeBits, required)
	}
	return selected, selectedFlags, nil
}

func (d *VulkanDevice) CreateCommandPool(queueFamilyIndex uint32, flags uint32) (*VulkanCommandPool, error) {
	var pool *VulkanCommandPool
	err := d.withDevice(func(handle vulkan.Device) error {
		if queueFamilyIndex != d.queueFamilyIndex {
			return fmt.Errorf("queue family %d was not enabled when this device was created", queueFamilyIndex)
		}
		flags |= uint32(vulkan.CommandPoolCreateResetCommandBufferBit)
		createInfo := vulkan.CommandPoolCreateInfo{
			SType:            vulkan.StructureTypeCommandPoolCreateInfo,
			Flags:            vulkan.CommandPoolCreateFlags(flags),
			QueueFamilyIndex: queueFamilyIndex,
		}
		var poolHandle vulkan.CommandPool
		result := vulkan.CreateCommandPool(handle, &createInfo, nil, &poolHandle)
		createInfo.Free()
		if result != vulkan.Success {
			return vkResultError("create Vulkan command pool", result)
		}
		pool = &VulkanCommandPool{
			device: d,
			handle: poolHandle,
			family: queueFamilyIndex,
		}
		d.resources.Add(1)
		return nil
	})
	return pool, err
}

func (d *VulkanDevice) Destroy() error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.destroyed {
		return nil
	}
	if count := d.resources.Load(); count != 0 {
		return fmt.Errorf("cannot destroy Vulkan device while %d child resource(s) are alive", count)
	}
	if d.handle != nil {
		if result := vulkan.DeviceWaitIdle(d.handle); result != vulkan.Success {
			return vkResultError("wait before destroying Vulkan device", result)
		}
		vulkan.DestroyDevice(d.handle, nil)
		d.handle = nil
	}
	if d.physical != nil && d.physical.instance != nil {
		d.physical.instance.devices.Add(-1)
	}
	d.destroyed = true
	return nil
}

func (d *VulkanDevice) IsDestroyed() bool {
	if d == nil {
		return true
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.destroyed
}

type VulkanQueue struct {
	mu      sync.Mutex
	device  *VulkanDevice
	handle  vulkan.Queue
	family  uint32
	index   uint32
	pending map[*VulkanCommandBuffer]struct{}
}

func (q *VulkanQueue) WaitIdle() error {
	if q == nil || q.device == nil {
		return fmt.Errorf("Vulkan queue is nil")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := q.device.withDevice(func(vulkan.Device) error {
		if q.handle == nil {
			return fmt.Errorf("Vulkan queue is invalid")
		}
		if result := vulkan.QueueWaitIdle(q.handle); result != vulkan.Success {
			return vkResultError("wait for Vulkan queue idle", result)
		}
		return nil
	}); err != nil {
		return err
	}
	for commandBuffer := range q.pending {
		commandBuffer.mu.Lock()
		commandBuffer.pending = false
		commandBuffer.mu.Unlock()
		delete(q.pending, commandBuffer)
	}
	return nil
}

func (q *VulkanQueue) Submit(commandBuffer *VulkanCommandBuffer) (*VulkanFence, error) {
	if q == nil || q.device == nil {
		return nil, fmt.Errorf("Vulkan queue is nil")
	}
	if commandBuffer == nil || commandBuffer.pool == nil {
		return nil, fmt.Errorf("Vulkan command buffer is nil")
	}
	if commandBuffer.device != q.device {
		return nil, fmt.Errorf("command buffer belongs to a different Vulkan device")
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	var fence *VulkanFence
	err := q.device.withDevice(func(handle vulkan.Device) error {
		commandBuffer.pool.mu.RLock()
		defer commandBuffer.pool.mu.RUnlock()
		commandBuffer.mu.Lock()
		defer commandBuffer.mu.Unlock()
		if commandBuffer.pool.destroyed || commandBuffer.handle == nil {
			return fmt.Errorf("Vulkan command buffer has been released")
		}
		if commandBuffer.recording || !commandBuffer.executable {
			return fmt.Errorf("Vulkan command buffer must be ended before submission")
		}
		if commandBuffer.pending {
			return fmt.Errorf("Vulkan command buffer is already pending execution")
		}
		if commandBuffer.pool.family != q.family {
			return fmt.Errorf("command buffer queue family does not match the queue")
		}

		fenceInfo := vulkan.FenceCreateInfo{SType: vulkan.StructureTypeFenceCreateInfo}
		var fenceHandle vulkan.Fence
		result := vulkan.CreateFence(handle, &fenceInfo, nil, &fenceHandle)
		fenceInfo.Free()
		if result != vulkan.Success {
			return vkResultError("create Vulkan submission fence", result)
		}
		submitInfo := vulkan.SubmitInfo{
			SType:              vulkan.StructureTypeSubmitInfo,
			CommandBufferCount: 1,
			PCommandBuffers:    []vulkan.CommandBuffer{commandBuffer.handle},
		}
		if result := vulkan.QueueSubmit(q.handle, 1, []vulkan.SubmitInfo{submitInfo}, fenceHandle); result != vulkan.Success {
			vulkan.DestroyFence(handle, fenceHandle, nil)
			return vkResultError("submit Vulkan command buffer", result)
		}
		commandBuffer.pending = true
		q.pending[commandBuffer] = struct{}{}
		fence = &VulkanFence{
			device:        q.device,
			handle:        fenceHandle,
			queue:         q,
			commandBuffer: commandBuffer,
		}
		q.device.resources.Add(1)
		return nil
	})
	return fence, err
}

func (q *VulkanQueue) FamilyIndex() uint32 {
	if q == nil {
		return 0
	}
	return q.family
}

func (q *VulkanQueue) Index() uint32 {
	if q == nil {
		return 0
	}
	return q.index
}

func (q *VulkanQueue) complete(commandBuffer *VulkanCommandBuffer) {
	if q == nil || commandBuffer == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	commandBuffer.mu.Lock()
	commandBuffer.pending = false
	commandBuffer.mu.Unlock()
	delete(q.pending, commandBuffer)
}

type VulkanBuffer struct {
	mu               sync.RWMutex
	mapMu            sync.Mutex
	device           *VulkanDevice
	handle           vulkan.Buffer
	memory           vulkan.DeviceMemory
	size             uint64
	allocationSize   uint64
	memoryProperties uint32
	usage            uint32
	destroyed        bool
}

func (b *VulkanBuffer) Size() uint64 {
	if b == nil {
		return 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.destroyed {
		return 0
	}
	return b.size
}

func (b *VulkanBuffer) Usage() uint32 {
	if b == nil {
		return 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.destroyed {
		return 0
	}
	return b.usage
}

func (b *VulkanBuffer) withBuffer(fn func(vulkan.Device, vulkan.Buffer, vulkan.DeviceMemory) error) error {
	if b == nil || b.device == nil {
		return fmt.Errorf("Vulkan buffer is nil")
	}
	return b.device.withDevice(func(device vulkan.Device) error {
		b.mu.RLock()
		defer b.mu.RUnlock()
		if b.destroyed || b.handle == vulkan.NullBuffer || b.memory == vulkan.NullDeviceMemory {
			return fmt.Errorf("Vulkan buffer has been destroyed")
		}
		return fn(device, b.handle, b.memory)
	})
}

func (b *VulkanBuffer) Write(data []byte, offset uint64) error {
	if len(data) == 0 {
		return nil
	}
	return b.withBuffer(func(device vulkan.Device, _ vulkan.Buffer, memory vulkan.DeviceMemory) error {
		b.mapMu.Lock()
		defer b.mapMu.Unlock()
		if b.memoryProperties&uint32(vulkan.MemoryPropertyHostVisibleBit) == 0 {
			return fmt.Errorf("Vulkan buffer memory is not host-visible")
		}
		if offset > b.size || uint64(len(data)) > b.size-offset {
			return fmt.Errorf("Vulkan buffer write range exceeds buffer size")
		}
		if b.allocationSize > uint64(^uint(0)>>1) {
			return fmt.Errorf("Vulkan buffer allocation is too large to map in this process")
		}
		var mapped unsafe.Pointer
		if result := vulkan.MapMemory(device, memory, 0, vulkan.DeviceSize(vulkan.WholeSize), 0, &mapped); result != vulkan.Success {
			return vkResultError("map Vulkan buffer memory for writing", result)
		}
		if mapped == nil {
			vulkan.UnmapMemory(device, memory)
			return fmt.Errorf("Vulkan returned a null mapped-memory pointer")
		}
		mappedBytes := unsafe.Slice((*byte)(mapped), int(b.allocationSize))
		copy(mappedBytes[int(offset):int(offset)+len(data)], data)
		var flushErr error
		if b.memoryProperties&uint32(vulkan.MemoryPropertyHostCoherentBit) == 0 {
			rangeInfo := vulkan.MappedMemoryRange{
				SType:  vulkan.StructureTypeMappedMemoryRange,
				Memory: memory,
				Offset: 0,
				Size:   vulkan.DeviceSize(vulkan.WholeSize),
			}
			if result := vulkan.FlushMappedMemoryRanges(device, 1, []vulkan.MappedMemoryRange{rangeInfo}); result != vulkan.Success {
				flushErr = vkResultError("flush Vulkan buffer memory", result)
			}
		}
		vulkan.UnmapMemory(device, memory)
		return flushErr
	})
}

func (b *VulkanBuffer) WriteString(data string, offset uint64) error {
	return b.Write([]byte(data), offset)
}

func (b *VulkanBuffer) Read(size, offset uint64) ([]byte, error) {
	if size == 0 {
		return []byte{}, nil
	}
	var data []byte
	err := b.withBuffer(func(device vulkan.Device, _ vulkan.Buffer, memory vulkan.DeviceMemory) error {
		b.mapMu.Lock()
		defer b.mapMu.Unlock()
		if b.memoryProperties&uint32(vulkan.MemoryPropertyHostVisibleBit) == 0 {
			return fmt.Errorf("Vulkan buffer memory is not host-visible")
		}
		if offset > b.size || size > b.size-offset {
			return fmt.Errorf("Vulkan buffer read range exceeds buffer size")
		}
		if b.allocationSize > uint64(^uint(0)>>1) || size > uint64(^uint(0)>>1) {
			return fmt.Errorf("Vulkan buffer allocation is too large to map in this process")
		}
		var mapped unsafe.Pointer
		if result := vulkan.MapMemory(device, memory, 0, vulkan.DeviceSize(vulkan.WholeSize), 0, &mapped); result != vulkan.Success {
			return vkResultError("map Vulkan buffer memory for reading", result)
		}
		if mapped == nil {
			vulkan.UnmapMemory(device, memory)
			return fmt.Errorf("Vulkan returned a null mapped-memory pointer")
		}
		if b.memoryProperties&uint32(vulkan.MemoryPropertyHostCoherentBit) == 0 {
			rangeInfo := vulkan.MappedMemoryRange{
				SType:  vulkan.StructureTypeMappedMemoryRange,
				Memory: memory,
				Offset: 0,
				Size:   vulkan.DeviceSize(vulkan.WholeSize),
			}
			if result := vulkan.InvalidateMappedMemoryRanges(device, 1, []vulkan.MappedMemoryRange{rangeInfo}); result != vulkan.Success {
				vulkan.UnmapMemory(device, memory)
				return vkResultError("invalidate Vulkan buffer memory", result)
			}
		}
		data = make([]byte, int(size))
		copy(data, unsafe.Slice((*byte)(mapped), int(b.allocationSize))[int(offset):int(offset+size)])
		vulkan.UnmapMemory(device, memory)
		return nil
	})
	return data, err
}

func (b *VulkanBuffer) Destroy() error {
	if b == nil || b.device == nil {
		return nil
	}
	return b.device.withDevice(func(device vulkan.Device) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.destroyed {
			return nil
		}
		if b.handle != vulkan.NullBuffer {
			vulkan.DestroyBuffer(device, b.handle, nil)
			b.handle = vulkan.NullBuffer
		}
		if b.memory != vulkan.NullDeviceMemory {
			vulkan.FreeMemory(device, b.memory, nil)
			b.memory = vulkan.NullDeviceMemory
		}
		b.destroyed = true
		b.device.resources.Add(-1)
		return nil
	})
}

type VulkanCommandPool struct {
	mu        sync.RWMutex
	device    *VulkanDevice
	handle    vulkan.CommandPool
	family    uint32
	destroyed bool
}

func (p *VulkanCommandPool) AllocateCommandBuffer(level uint32) (*VulkanCommandBuffer, error) {
	if p == nil || p.device == nil {
		return nil, fmt.Errorf("Vulkan command pool is nil")
	}
	var commandBuffer *VulkanCommandBuffer
	err := p.device.withDevice(func(device vulkan.Device) error {
		p.mu.RLock()
		defer p.mu.RUnlock()
		if p.destroyed || p.handle == vulkan.NullCommandPool {
			return fmt.Errorf("Vulkan command pool has been destroyed")
		}
		if level > uint32(vulkan.CommandBufferLevelSecondary) {
			return fmt.Errorf("invalid Vulkan command buffer level %d", level)
		}
		allocateInfo := vulkan.CommandBufferAllocateInfo{
			SType:              vulkan.StructureTypeCommandBufferAllocateInfo,
			CommandPool:        p.handle,
			Level:              vulkan.CommandBufferLevel(level),
			CommandBufferCount: 1,
		}
		handles := make([]vulkan.CommandBuffer, 1)
		result := vulkan.AllocateCommandBuffers(device, &allocateInfo, handles)
		allocateInfo.Free()
		if result != vulkan.Success {
			return vkResultError("allocate Vulkan command buffer", result)
		}
		commandBuffer = &VulkanCommandBuffer{
			device: p.device,
			pool:   p,
			handle: handles[0],
		}
		return nil
	})
	return commandBuffer, err
}

func (p *VulkanCommandPool) Destroy() error {
	if p == nil || p.device == nil {
		return nil
	}
	return p.device.withDevice(func(device vulkan.Device) error {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.destroyed {
			return nil
		}
		if p.handle != vulkan.NullCommandPool {
			vulkan.DestroyCommandPool(device, p.handle, nil)
			p.handle = vulkan.NullCommandPool
		}
		p.destroyed = true
		p.device.resources.Add(-1)
		return nil
	})
}

type VulkanCommandBuffer struct {
	mu         sync.RWMutex
	device     *VulkanDevice
	pool       *VulkanCommandPool
	handle     vulkan.CommandBuffer
	recording  bool
	executable bool
	pending    bool
}

func (c *VulkanCommandBuffer) withCommandBuffer(fn func(vulkan.Device, vulkan.CommandBuffer) error) error {
	if c == nil || c.device == nil || c.pool == nil {
		return fmt.Errorf("Vulkan command buffer is nil")
	}
	return c.device.withDevice(func(device vulkan.Device) error {
		c.pool.mu.RLock()
		defer c.pool.mu.RUnlock()
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.pool.destroyed || c.pool.handle == vulkan.NullCommandPool || c.handle == nil {
			return fmt.Errorf("Vulkan command buffer has been released")
		}
		return fn(device, c.handle)
	})
}

func (c *VulkanCommandBuffer) Begin(flags uint32) error {
	return c.withCommandBuffer(func(_ vulkan.Device, handle vulkan.CommandBuffer) error {
		if c.recording || c.pending {
			return fmt.Errorf("Vulkan command buffer is already recording or pending execution")
		}
		beginInfo := vulkan.CommandBufferBeginInfo{
			SType: vulkan.StructureTypeCommandBufferBeginInfo,
			Flags: vulkan.CommandBufferUsageFlags(flags),
		}
		result := vulkan.BeginCommandBuffer(handle, &beginInfo)
		beginInfo.Free()
		if result != vulkan.Success {
			return vkResultError("begin Vulkan command buffer", result)
		}
		c.recording = true
		c.executable = false
		return nil
	})
}

func (c *VulkanCommandBuffer) Finish() error {
	return c.withCommandBuffer(func(_ vulkan.Device, handle vulkan.CommandBuffer) error {
		if !c.recording {
			return fmt.Errorf("Vulkan command buffer is not recording")
		}
		if result := vulkan.EndCommandBuffer(handle); result != vulkan.Success {
			return vkResultError("end Vulkan command buffer", result)
		}
		c.recording = false
		c.executable = true
		return nil
	})
}

func (c *VulkanCommandBuffer) Reset(flags uint32) error {
	return c.withCommandBuffer(func(_ vulkan.Device, handle vulkan.CommandBuffer) error {
		if c.recording || c.pending {
			return fmt.Errorf("cannot reset a recording or pending Vulkan command buffer")
		}
		if result := vulkan.ResetCommandBuffer(handle, vulkan.CommandBufferResetFlags(flags)); result != vulkan.Success {
			return vkResultError("reset Vulkan command buffer", result)
		}
		c.executable = false
		return nil
	})
}

func (c *VulkanCommandBuffer) CopyBuffer(source, destination *VulkanBuffer, size, sourceOffset, destinationOffset uint64) error {
	if c == nil || source == nil || destination == nil {
		return fmt.Errorf("command buffer, source, and destination are required")
	}
	if source.device != c.device || destination.device != c.device {
		return fmt.Errorf("Vulkan buffers and command buffer must belong to the same device")
	}
	if size == 0 || sourceOffset%4 != 0 || destinationOffset%4 != 0 || size%4 != 0 ||
		sourceOffset > source.size || size > source.size-sourceOffset ||
		destinationOffset > destination.size || size > destination.size-destinationOffset {
		return fmt.Errorf("Vulkan buffer copy range must be non-zero, 4-byte aligned, and within both buffers")
	}
	if source.usage&uint32(vulkan.BufferUsageTransferSrcBit) == 0 {
		return fmt.Errorf("source Vulkan buffer was not created with TRANSFER_SRC usage")
	}
	if destination.usage&uint32(vulkan.BufferUsageTransferDstBit) == 0 {
		return fmt.Errorf("destination Vulkan buffer was not created with TRANSFER_DST usage")
	}
	return c.withCommandBuffer(func(_ vulkan.Device, commandHandle vulkan.CommandBuffer) error {
		if !c.recording {
			return fmt.Errorf("Vulkan command buffer must be recording")
		}
		source.mu.RLock()
		defer source.mu.RUnlock()
		destination.mu.RLock()
		defer destination.mu.RUnlock()
		if source.destroyed || destination.destroyed {
			return fmt.Errorf("cannot copy from or to a destroyed Vulkan buffer")
		}
		region := vulkan.BufferCopy{
			SrcOffset: vulkan.DeviceSize(sourceOffset),
			DstOffset: vulkan.DeviceSize(destinationOffset),
			Size:      vulkan.DeviceSize(size),
		}
		vulkan.CmdCopyBuffer(commandHandle, source.handle, destination.handle, 1, []vulkan.BufferCopy{region})
		return nil
	})
}

func (c *VulkanCommandBuffer) FillBuffer(destination *VulkanBuffer, offset, size uint64, value uint32) error {
	if c == nil || destination == nil || destination.device != c.device {
		return fmt.Errorf("destination buffer must belong to the same Vulkan device")
	}
	if offset%4 != 0 || size%4 != 0 || size == 0 || offset > destination.size || size > destination.size-offset {
		return fmt.Errorf("Vulkan fill range must be non-zero, 4-byte aligned, and within the buffer")
	}
	if destination.usage&uint32(vulkan.BufferUsageTransferDstBit) == 0 {
		return fmt.Errorf("destination Vulkan buffer was not created with TRANSFER_DST usage")
	}
	return c.withCommandBuffer(func(_ vulkan.Device, commandHandle vulkan.CommandBuffer) error {
		if !c.recording {
			return fmt.Errorf("Vulkan command buffer must be recording")
		}
		destination.mu.RLock()
		defer destination.mu.RUnlock()
		if destination.destroyed {
			return fmt.Errorf("destination Vulkan buffer has been destroyed")
		}
		vulkan.CmdFillBuffer(commandHandle, destination.handle, vulkan.DeviceSize(offset), vulkan.DeviceSize(size), value)
		return nil
	})
}

func (c *VulkanCommandBuffer) IsRecording() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.recording
}

func (c *VulkanCommandBuffer) IsExecutable() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.executable
}

func (c *VulkanCommandBuffer) IsPending() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.pending
}

type VulkanFence struct {
	mu            sync.RWMutex
	device        *VulkanDevice
	handle        vulkan.Fence
	queue         *VulkanQueue
	commandBuffer *VulkanCommandBuffer
	destroyed     bool
}

func (f *VulkanFence) withFence(fn func(vulkan.Device, vulkan.Fence) error) error {
	if f == nil || f.device == nil {
		return fmt.Errorf("Vulkan fence is nil")
	}
	return f.device.withDevice(func(device vulkan.Device) error {
		f.mu.RLock()
		defer f.mu.RUnlock()
		if f.destroyed || f.handle == vulkan.NullFence {
			return fmt.Errorf("Vulkan fence has been destroyed")
		}
		return fn(device, f.handle)
	})
}

func (f *VulkanFence) WaitForever() error {
	completed, err := f.Wait(vulkan.WholeSize)
	if err != nil {
		return err
	}
	if !completed {
		return fmt.Errorf("Vulkan fence wait returned without completion")
	}
	return nil
}

func (f *VulkanFence) Wait(timeout uint64) (bool, error) {
	completed := false
	err := f.withFence(func(device vulkan.Device, handle vulkan.Fence) error {
		result := vulkan.WaitForFences(device, 1, []vulkan.Fence{handle}, vulkan.True, timeout)
		switch result {
		case vulkan.Success:
			completed = true
			return nil
		case vulkan.Timeout:
			return nil
		default:
			return vkResultError("wait for Vulkan fence", result)
		}
	})
	if err == nil && completed {
		f.markCommandBufferComplete()
	}
	return completed, err
}

func (f *VulkanFence) IsSignaled() (bool, error) {
	signaled := false
	err := f.withFence(func(device vulkan.Device, handle vulkan.Fence) error {
		result := vulkan.GetFenceStatus(device, handle)
		switch result {
		case vulkan.Success:
			signaled = true
			return nil
		case vulkan.NotReady:
			return nil
		default:
			return vkResultError("query Vulkan fence", result)
		}
	})
	if err == nil && signaled {
		f.markCommandBufferComplete()
	}
	return signaled, err
}

func (f *VulkanFence) markCommandBufferComplete() {
	if f == nil || f.queue == nil || f.commandBuffer == nil {
		return
	}
	f.queue.complete(f.commandBuffer)
	f.commandBuffer = nil
}

func (f *VulkanFence) Destroy() error {
	if f == nil || f.device == nil {
		return nil
	}
	var completed bool
	err := f.device.withDevice(func(device vulkan.Device) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.destroyed {
			return nil
		}
		if f.handle != vulkan.NullFence {
			if result := vulkan.GetFenceStatus(device, f.handle); result == vulkan.NotReady {
				return fmt.Errorf("cannot destroy an unsignaled Vulkan fence; wait for it first")
			} else if result != vulkan.Success {
				return vkResultError("query Vulkan fence before destruction", result)
			}
			vulkan.DestroyFence(device, f.handle, nil)
			f.handle = vulkan.NullFence
		}
		f.destroyed = true
		f.device.resources.Add(-1)
		completed = true
		return nil
	})
	if err == nil && completed {
		f.markCommandBufferComplete()
	}
	return err
}

func vkResultError(operation string, result vulkan.Result) error {
	return fmt.Errorf("%s: Vulkan result %d", operation, int32(result))
}
