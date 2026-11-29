package opcda

const opcEInvalidHandle HRESULT = -1073479679 // 0xC0040001

type itemRegistration struct {
	ItemID        DAItemID
	ServerHandle  uint32
	CanonicalType DAVarType
	AccessRights  DAAccessRights
	Generation    uint64
	Sequence      uint64
}

func (registration itemRegistration) version() ItemRegistrationVersion {
	return ItemRegistrationVersion{ConnectionGeneration: registration.Generation, Sequence: registration.Sequence}
}

type registrationCache struct {
	maximum    int
	generation uint64
	items      map[DAItemID]itemRegistration
}

func newRegistrationCache(maximum int, generation uint64) *registrationCache {
	return &registrationCache{
		maximum:    maximum,
		generation: generation,
		items:      make(map[DAItemID]itemRegistration),
	}
}

func (cache *registrationCache) get(itemID DAItemID) (itemRegistration, bool) {
	registration, ok := cache.items[itemID]
	if !ok || registration.Generation != cache.generation {
		return itemRegistration{}, false
	}
	return registration, true
}

func (cache *registrationCache) put(registration itemRegistration) bool {
	if registration.Generation != cache.generation {
		return false
	}
	if _, exists := cache.items[registration.ItemID]; !exists && len(cache.items) >= cache.maximum {
		return false
	}
	cache.items[registration.ItemID] = registration
	return true
}

func (cache *registrationCache) remaining() int {
	remaining := cache.maximum - len(cache.items)
	if remaining < 0 {
		return 0
	}
	return remaining
}

// discardInvalidHandle lets a later request register this item again.
func (cache *registrationCache) discardInvalidHandle(itemID DAItemID, handle uint32, hr HRESULT) {
	if hr != opcEInvalidHandle {
		return
	}
	if registration, ok := cache.get(itemID); ok && registration.ServerHandle == handle {
		delete(cache.items, itemID)
	}
}

func (cache *registrationCache) reset(generation uint64) {
	cache.generation = generation
	cache.items = make(map[DAItemID]itemRegistration)
}
