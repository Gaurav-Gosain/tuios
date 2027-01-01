package main

import (
	"fmt"
	"io"
	"os"
)

func cliFprintf1(w io.Writer, format string, a any) (int, error) {
	return fmt.Fprintf(w, format, a)
}

func cliFprintf2(w io.Writer, format string, a, b any) (int, error) {
	return fmt.Fprintf(w, format, a, b)
}

func cliFprintf3(w io.Writer, format string, a, b, c any) (int, error) {
	return fmt.Fprintf(w, format, a, b, c)
}

func cliFprintf4(w io.Writer, format string, a, b, c, d any) (int, error) {
	return fmt.Fprintf(w, format, a, b, c, d)
}

func cliPrintf1(format string, a any) (int, error) {
	return fmt.Printf(format, a)
}

func cliPrintf2(format string, a, b any) (int, error) {
	return fmt.Printf(format, a, b)
}

func cliPrintf3(format string, a, b, c any) (int, error) {
	return fmt.Printf(format, a, b, c)
}

func cliPrintf4(format string, a, b, c, d any) (int, error) {
	return fmt.Printf(format, a, b, c, d)
}

func cliWrite(w io.Writer, line any) (int, error) {
	if sw, ok := w.(io.StringWriter); ok {
		return sw.WriteString(line.(string))
	}
	return fmt.Fprint(w, line)
}

func cliWriteStdout(s string) (int, error) {
	return os.Stdout.WriteString(s)
}
