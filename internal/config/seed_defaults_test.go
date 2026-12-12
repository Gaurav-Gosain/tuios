package config_test

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestAnUnknownKeyWithANumberPastInt64IsRefused(t *testing.T) {
	_, err := config.ParseUserConfig([]byte("0=10000000000000000000\n"))
	if err == nil || !strings.Contains(err.Error(), "64-bit") {
		t.Fatalf("ParseUserConfig with a number past int64 under an unknown key: err = %v, want the integer error", err)
	}
	cfg, err := config.ParseUserConfig([]byte("0=1\n"))
	if err != nil {
		t.Fatalf("ParseUserConfig with a small number under an unknown key: %v", err)
	}
	if p := cfg.Appearance.PrefixRepeatTime; p == nil || *p != config.PrefixRepeatTimeDefault {
		t.Fatalf("prefix_repeat_time = %v, want the seeded default %d", p, config.PrefixRepeatTimeDefault)
	}
}
