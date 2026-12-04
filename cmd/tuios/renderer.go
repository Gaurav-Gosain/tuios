package main

import (
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/sessionrender"
)

func init() { session.SetRenderer(sessionrender.Renderer{}) }
