package ocr

import (
	"fmt"
	"sort"
	"sync"
)

// EngineFactory constructs a ManagedEngine instance for a given runtime configuration.
type EngineFactory func(cfg EngineConfig, hw HardwareInfo) (ManagedEngine, error)

// DescriptorFunc returns lightweight status/metadata without loading heavy models.
type DescriptorFunc func(cfg EngineConfig, hw HardwareInfo) EngineDescriptor

type registryEntry struct {
	factory    EngineFactory
	descriptor DescriptorFunc
	order      int
}

// Registry (OcrEngineRegistry) holds registered pluggable OCR engine factories.
type Registry struct {
	mu      sync.RWMutex
	entries map[EngineID]registryEntry
	nextOrd int
}

// NewRegistry creates an empty OCR engine registry.
func NewRegistry() *Registry {
	return &Registry{entries: make(map[EngineID]registryEntry)}
}

// Register adds or replaces an OCR engine factory and descriptor provider.
func (r *Registry) Register(id EngineID, factory EngineFactory, desc DescriptorFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ord := r.nextOrd
	if existing, ok := r.entries[id]; ok {
		ord = existing.order
	} else {
		r.nextOrd++
	}
	r.entries[id] = registryEntry{
		factory:    factory,
		descriptor: desc,
		order:      ord,
	}
}

// Create instantiates the engine registered under id.
func (r *Registry) Create(id EngineID, cfg EngineConfig, hw HardwareInfo) (ManagedEngine, error) {
	r.mu.RLock()
	entry, ok := r.entries[id]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("OCR engine %q is not registered", id)
	}
	if entry.factory == nil {
		return nil, fmt.Errorf("OCR engine %q has no factory configured", id)
	}
	return entry.factory(cfg, hw)
}

// Describe returns the descriptor for id without instantiating/loading the engine.
func (r *Registry) Describe(id EngineID, cfg EngineConfig, hw HardwareInfo) (EngineDescriptor, bool) {
	r.mu.RLock()
	entry, ok := r.entries[id]
	r.mu.RUnlock()
	if !ok || entry.descriptor == nil {
		return EngineDescriptor{}, false
	}
	return entry.descriptor(cfg, hw), true
}

// List returns descriptors for all registered engines in registration order.
func (r *Registry) List(cfg EngineConfig, hw HardwareInfo) []EngineDescriptor {
	r.mu.RLock()
	type ordered struct {
		ord int
		fn  DescriptorFunc
	}
	items := make([]ordered, 0, len(r.entries))
	for _, e := range r.entries {
		if e.descriptor != nil {
			items = append(items, ordered{ord: e.order, fn: e.descriptor})
		}
	}
	r.mu.RUnlock()

	sort.Slice(items, func(i, j int) bool { return items[i].ord < items[j].ord })
	out := make([]EngineDescriptor, len(items))
	for i, it := range items {
		out[i] = it.fn(cfg, hw)
	}
	return out
}

// DefaultRegistry returns a registry pre-populated with all built-in and planned engines.
func DefaultRegistry() *Registry {
	reg := NewRegistry()
	reg.Register(EngineWindowsOCR, newWindowsAdapter, describeWindowsOCR)
	reg.Register(EnginePaddleOCR, newPaddleAdapter, describePaddleOCR)
	reg.Register(EngineTesseract, newTesseractAdapter, describeTesseract)
	reg.Register(EngineEasyOCR, newEasyOCRAdapter, describeEasyOCR)
	reg.Register(EngineDocTR, newDocTRAdapter, describeDocTR)
	return reg
}
