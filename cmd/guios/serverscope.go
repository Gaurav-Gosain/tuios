package main

import (
	"fmt"
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
)

func init() {
	if err := serverscope.ApplyEnv(); err != nil {
		fmt.Fprintf(os.Stderr, "guios: %v.\n", err)
		os.Exit(1)
	}
}
