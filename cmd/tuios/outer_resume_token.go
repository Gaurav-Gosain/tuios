package main

import (
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"tuios.dev/progresume"
)

var outerResumeToken string

func takeOuterResumeToken() string {
	if tok := app.TakeHostResumeToken(); tok != "" {
		outerResumeToken = tok
	}
	return outerResumeToken
}

func clientExecEnv() []string {
	env := os.Environ()
	if outerResumeToken != "" {
		env = append(env, progresume.TokenEnv+"="+outerResumeToken)
	}
	return env
}
