package relay

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestBuildEndsInMultibyteCharacter(t *testing.T) {
	k := newKey(t)
	r := startRelay(t, nil, k)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	build := strings.Repeat("a", maxBuild-1) + "é"
	c, err := Dial(ctx, ClientConfig{Key: k, URL: r.url, Pin: r.pin, Build: build})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
}
