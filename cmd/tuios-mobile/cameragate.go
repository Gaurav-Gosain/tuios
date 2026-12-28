package main

import (
	"context"
	"errors"
	"log"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/permissionflow"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

type cameraGate struct {
	now     atomic.Int64
	asking  atomic.Bool
	changed func()
}

func newCameraGate(changed func()) *cameraGate {
	g := &cameraGate{changed: changed}
	g.now.Store(int64(phone.CameraAsk))
	return g
}

func (g *cameraGate) state() phone.CameraState { return phone.CameraState(g.now.Load()) }

func (g *cameraGate) set(st phone.CameraState) {
	if g.now.Swap(int64(st)) != int64(st) {
		g.changed()
	}
}

func (g *cameraGate) none() { g.set(phone.CameraNone) }

func cameraState(st permissionflow.Status, err error) phone.CameraState {
	switch {
	case errors.Is(err, errors.ErrUnsupported), st == permissionflow.Granted:
		return phone.CameraOn
	case st == permissionflow.Denied:
		return phone.CameraOff
	}
	return phone.CameraAsk
}

func (g *cameraGate) check() {
	if g.asking.Load() || g.state() == phone.CameraNone {
		return
	}
	g.set(cameraState(permissionflow.Check(permissionflow.Camera)))
}

func (g *cameraGate) ask() {
	if !g.asking.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer g.asking.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		st, err := permissionflow.Request(ctx, permissionflow.Camera)
		if err != nil {
			log.Printf("camera: ask: %v", err)
		}
		if got := cameraState(st, err); got != phone.CameraAsk {
			g.set(got)
			return
		}
		g.set(phone.CameraOff)
	}()
}
