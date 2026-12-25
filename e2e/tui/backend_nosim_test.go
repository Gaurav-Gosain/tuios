//go:build nosim

package tuie2e

import (
	"errors"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func setupSim() error {
	return errors.New("this suite was built with the tag nosim, so it has no sim backend: build it without the tag")
}

func setupSimSettle() error { return nil }

func stopSimSettle() {}

func simBeforeCLIEnv(*testing.T, string, []string, []string) (string, bool) { return "", false }

func simRealDaemonCheck(*testing.T, string) {}

func simStopDaemon(string) {}

func simSettleMarksOf(*tuitest.Terminal) string { return "" }

func simSent(*tuitest.Terminal) (int64, bool) { return 0, false }

func simStart(*testing.T, string, startOpts, []string, []string, string, []tuitest.Option) *tuitest.Terminal {
	return nil
}
