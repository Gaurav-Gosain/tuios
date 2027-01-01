package jsonx

// Object1 makes an object with one field.
//
// The release overlay passes up to four fields directly to a constructor.
// Object takes a slice for larger objects.
// Each call returns a fresh map.
//
//go:noinline
func Object1(k string, v any) map[string]any {
	return map[string]any{k: v}
}

// Object2 makes an object with two fields.
//
//go:noinline
func Object2(a string, x any, b string, y any) map[string]any {
	return map[string]any{a: x, b: y}
}

// Object3 makes an object with three fields.
//
//go:noinline
func Object3(a string, x any, b string, y any, c string, z any) map[string]any {
	return map[string]any{a: x, b: y, c: z}
}

// Object4 makes an object with four fields.
//
//go:noinline
func Object4(a string, w any, b string, x any, c string, y any, d string, z any) map[string]any {
	return map[string]any{a: w, b: x, c: y, d: z}
}

// Field holds one key and value in an object literal.
type Field struct {
	Key   string
	Value any
}

// Object makes an object from fields in source order.
//
//go:noinline
func Object(fields []Field) map[string]any {
	m := make(map[string]any, len(fields))
	for _, field := range fields {
		m[field.Key] = field.Value
	}
	return m
}

// Set adds or replaces one field in an existing object.
//
//go:noinline
func Set(m map[string]any, key string, value any) {
	m[key] = value
}
