// Package slicex provides out-of-line slice append helpers to share append
// growth and write-barrier code across cold call sites.
package slicex

// Append appends v to s.
//
//go:noinline
func Append[S ~[]E, E any](s S, v E) S {
	return append(s, v)
}

// Append2 appends a and b to s.
//
//go:noinline
func Append2[S ~[]E, E any](s S, a, b E) S {
	return append(s, a, b)
}

// Append3 appends a, b and c to s.
//
//go:noinline
func Append3[S ~[]E, E any](s S, a, b, c E) S {
	return append(s, a, b, c)
}

// AppendSlice appends src to s.
//
//go:noinline
func AppendSlice[S ~[]E, E any](s, src S) S {
	return append(s, src...)
}

// AppendString appends v to s.
//
//go:noinline
func AppendString(s []string, v string) []string {
	return append(s, v)
}

// AppendString2 appends a and b to s.
//
//go:noinline
func AppendString2(s []string, a, b string) []string {
	return append(s, a, b)
}

// AppendString3 appends a, b and c to s.
//
//go:noinline
func AppendString3(s []string, a, b, c string) []string {
	return append(s, a, b, c)
}

// AppendStrings appends src to s.
//
//go:noinline
func AppendStrings(s, src []string) []string {
	return append(s, src...)
}

// AppendByte appends v to s.
//
//go:noinline
func AppendByte(s []byte, v byte) []byte {
	return append(s, v)
}

// AppendByte2 appends a and b to s.
//
//go:noinline
func AppendByte2(s []byte, a, b byte) []byte {
	return append(s, a, b)
}

// AppendByte3 appends a, b and c to s.
//
//go:noinline
func AppendByte3(s []byte, a, b, c byte) []byte {
	return append(s, a, b, c)
}

// AppendInt appends v to s.
//
//go:noinline
func AppendInt(s []int, v int) []int {
	return append(s, v)
}

// AppendInt2 appends a and b to s.
//
//go:noinline
func AppendInt2(s []int, a, b int) []int {
	return append(s, a, b)
}

// AppendAny appends v to s.
//
//go:noinline
func AppendAny(s []any, v any) []any {
	return append(s, v)
}

// AppendAny2 appends a and b to s.
//
//go:noinline
func AppendAny2(s []any, a, b any) []any {
	return append(s, a, b)
}
