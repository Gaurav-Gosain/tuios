package errfmt

import (
	"fmt"
	"io"
)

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

// Sprintf1 formats a string with one operand for the release overlay.
//
//go:noinline
func Sprintf1(format string, a any) string {
	return fmt.Sprintf(format, a)
}

// Sprintf2 formats a string with two operands for the release overlay.
//
//go:noinline
func Sprintf2(format string, a, b any) string {
	return fmt.Sprintf(format, a, b)
}

// Sprintf3 formats a string with three operands for the release overlay.
//
//go:noinline
func Sprintf3(format string, a, b, c any) string {
	return fmt.Sprintf(format, a, b, c)
}

// Sprintf4 formats a string with four operands for the release overlay.
//
//go:noinline
func Sprintf4(format string, a, b, c, d any) string {
	return fmt.Sprintf(format, a, b, c, d)
}

// Fprintf1 writes formatted text with one operand for the release overlay.
//
//go:noinline
func Fprintf1(w io.Writer, format string, a any) (int, error) {
	return fmt.Fprintf(w, format, a)
}

// Fprintf2 writes formatted text with two operands for the release overlay.
//
//go:noinline
func Fprintf2(w io.Writer, format string, a, b any) (int, error) {
	return fmt.Fprintf(w, format, a, b)
}

// Fprintf3 writes formatted text with three operands for the release overlay.
//
//go:noinline
func Fprintf3(w io.Writer, format string, a, b, c any) (int, error) {
	return fmt.Fprintf(w, format, a, b, c)
}

// Fprintf4 writes formatted text with four operands for the release overlay.
//
//go:noinline
func Fprintf4(w io.Writer, format string, a, b, c, d any) (int, error) {
	return fmt.Fprintf(w, format, a, b, c, d)
}
