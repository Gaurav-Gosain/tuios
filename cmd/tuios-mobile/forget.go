//go:build devicetest

package main

import (
	"log"
	"os"

	"github.com/Gaurav-Gosain/mygo/v2"
)

func init() {
	if os.Getenv("TUIOS_FORGET_KEY") == "" {
		return
	}
	mygo.App.WhenReady(func() {
		log.Printf("the key is forgotten: %v", mygo.Secrets.Delete(deviceKeyName))
		os.Exit(0)
	})
}
