package trpclient

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

func TestTRPLinkAnswerKeepsRefusalsSeparateFromInterruptions(t *testing.T) {
	for _, tc := range []struct {
		code    uint64
		message string
		refused bool
	}{
		{session.CodeNotAuthorized, "The host\nrefused this key.", true},
		{session.CodeNotAllowed, trplink.ReasonConns, true},
		{session.CodeNotAllowed, trplink.ReasonFamily + "link", true},
		{session.CodeNotAllowed, "link-peer refused: invalid name", true},
		{session.CodeNotAllowed, trplink.ReasonDaemonDown, false},
		{session.CodeNotAllowed, "the server no longer holds this link stream", false},
		{session.CodeTimeout, "timeout", false},
	} {
		var b bytes.Buffer
		reply := session.ErrorMsg{Code: tc.code, Message: tc.message}
		if err := frame.NewWriter(&b).WriteFrame(frame.TypeError, reply.Append(nil)); err != nil {
			t.Fatal(err)
		}
		err := readLinkAnswer(&b)
		_, refused := errors.AsType[*federation.LinkRefusal](err)
		if !errors.Is(err, ErrLinkRefused) || refused != tc.refused || strings.Contains(err.Error(), "\n") {
			t.Errorf("answer %q gave %v, permanent refusal %v", tc.message, err, refused)
		}
	}
}
