package session

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"tuios.dev/trp/internal/linkshim"
)

func TestE2EForwardCarriesBothWaysAndRefuses(t *testing.T) {
	c, s := pair(t, true, linkshim.Profile{})
	ctx := ctx10(t)
	go func() {
		for {
			_, st, err := AcceptStream(ctx, s)
			if err != nil {
				return
			}
			go func() {
				fc, port, err := AcceptForward(st)
				if err != nil {
					return
				}
				if port != 8080 {
					fc.Refuse(CodeNotAllowed, "nothing listens on that port")
					return
				}
				if fc.Ready() != nil {
					return
				}
				got, _ := io.ReadAll(fc)
				_, _ = fc.Write(bytes.ToUpper(got))
				_ = fc.CloseWrite()
			}()
		}
	}()
	fc, err := OpenForward(ctx, c, 1, 8080, nil)
	if err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte("forward "), 20000)
	if _, err := fc.Write(big); err != nil {
		t.Fatal(err)
	}
	if err := fc.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	back, err := io.ReadAll(fc)
	if err != nil || !bytes.Equal(back, bytes.ToUpper(big)) {
		t.Fatalf("got %d bytes back, err %v, want %d upper-case bytes", len(back), err, len(big))
	}
	_ = fc.Close()

	_, err = OpenForward(ctx, c, 2, 9, nil)
	if fe, ok := errors.AsType[*ForwardError](err); !ok || fe.Code != CodeNotAllowed {
		t.Fatalf("a refused forward gave %v, want a ForwardError with CodeNotAllowed", err)
	}
}
