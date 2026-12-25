//go:build devicetest

package main

import (
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
)

func init() {
	if os.Getenv("TUIOS_FORGET_KEY") == "" {
		mygo.App.WhenReady(quits)
		return
	}
	mygo.App.WhenReady(func() {
		log.Printf("the key is forgotten: %v", mygo.Secrets.Delete(deviceKeyName))
		os.Exit(0)
	})
}

func quits() {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return
	}
	go func() {
		for ; ; time.Sleep(time.Second) {
			if os.Remove(filepath.Join(dir, "quit")) == nil {
				log.Print("the test ends the app")
				os.Exit(0)
			}
		}
	}()
}
