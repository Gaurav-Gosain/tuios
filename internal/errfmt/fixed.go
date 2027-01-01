package errfmt

import "fmt"

// Errorf1 formats an error with one operand for the release overlay.
//
//go:noinline
func Errorf1(format string, a any) error {
	return fmt.Errorf(format, a)
}

// Errorf2 formats an error with two operands for the release overlay.
//
//go:noinline
func Errorf2(format string, a, b any) error {
	return fmt.Errorf(format, a, b)
}

// Errorf3 formats an error with three operands for the release overlay.
//
//go:noinline
func Errorf3(format string, a, b, c any) error {
	return fmt.Errorf(format, a, b, c)
}

// Errorf4 formats an error with four operands for the release overlay.
//
//go:noinline
func Errorf4(format string, a, b, c, d any) error {
	return fmt.Errorf(format, a, b, c, d)
}
