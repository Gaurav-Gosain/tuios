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

// Append4 appends a, b, c and d to s.
//
//go:noinline
func Append4[S ~[]E, E any](s S, a, b, c, d E) S {
	return append(s, a, b, c, d)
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

// AppendString4 appends a, b, c and d to s.
//
//go:noinline
func AppendString4(s []string, a, b, c, d string) []string {
	return append(s, a, b, c, d)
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

// AppendByte4 appends a, b, c and d to s.
//
//go:noinline
func AppendByte4(s []byte, a, b, c, d byte) []byte {
	return append(s, a, b, c, d)
}

// AppendBytes appends src bytes or string to s.
//
//go:noinline
func AppendBytes[B ~[]byte | ~string](s []byte, src B) []byte {
	return append(s, src...)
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

// AppendInts appends src to s.
//
//go:noinline
func AppendInts(s, src []int) []int {
	return append(s, src...)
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

// AppendAnys appends src to s.
//
//go:noinline
func AppendAnys(s, src []any) []any {
	return append(s, src...)
}
