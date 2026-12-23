// Command tml-runner runs the document that tuios tml build adds to it.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"

	"github.com/Gaurav-Gosain/tuios/internal/tmlapp"
	"github.com/Gaurav-Gosain/tuios/internal/tmlpack"
)

func main() {
	src, err := design()
	if err != nil {
		fmt.Fprintln(os.Stderr, tmlpack.Marker+runtime.GOOS+"/"+runtime.GOARCH+".", err)
		os.Exit(2)
	}
	os.Exit(tmlapp.Run(src, func(value json.RawMessage) {
		fmt.Println(string(value))
	}))
}

func design() ([]byte, error) {
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return tmlpack.Read(f, info.Size())
}
