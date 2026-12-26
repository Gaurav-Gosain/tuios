package common

// OrderedMap stores values by name in insertion order.
type OrderedMap[V any] struct {
	keys []string
	m    map[string]V
}

// NewOrderedMap creates an empty map.
func NewOrderedMap[V any]() *OrderedMap[V] { return &OrderedMap[V]{m: map[string]V{}} }

// Get returns the value and whether the key exists.
func (o *OrderedMap[V]) Get(k string) (V, bool) {
	v, ok := o.m[k]
	return v, ok
}

// Set replaces an existing value in place or appends a new key.
func (o *OrderedMap[V]) Set(k string, v V) {
	if _, ok := o.m[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.m[k] = v
}

// Has reports whether the key exists.
func (o *OrderedMap[V]) Has(k string) bool {
	_, ok := o.m[k]
	return ok
}

// All visits each entry in insertion order.
func (o *OrderedMap[V]) All(yield func(string, V) bool) {
	for _, key := range o.keys {
		if !yield(key, o.m[key]) {
			return
		}
	}
}

// Len returns the number of distinct keys.
func (o *OrderedMap[V]) Len() int { return len(o.keys) }
