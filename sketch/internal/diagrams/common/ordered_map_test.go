package common

import (
	"slices"
	"testing"
)

func TestOrderedMapReplacement(t *testing.T) {
	m := NewOrderedMap[int]()
	m.Set("b", 1)
	m.Set("a", 2)
	m.Set("b", 3)
	if m.Len() != 2 || !m.Has("a") || m.Has("c") {
		t.Fatalf("unexpected entries %v", m)
	}
	var keys []string
	var values []int
	for key, value := range m.All {
		keys = append(keys, key)
		values = append(values, value)
	}
	if !slices.Equal(keys, []string{"b", "a"}) || !slices.Equal(values, []int{3, 2}) {
		t.Fatalf("unexpected order %v %v", keys, values)
	}
	for key := range m.All {
		if key != "b" {
			t.Fatal(key)
		}
		break
	}
}
