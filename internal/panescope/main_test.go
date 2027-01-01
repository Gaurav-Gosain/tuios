package panescope

import (
	"net"
	"os"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

const restHelper = "TUIOS_TEST_REST_LISTEN"

func TestMain(m *testing.M) {
	if network, addr, ok := strings.Cut(os.Getenv(restHelper), " "); ok {
		serveForTest(network, addr)
	}
	os.Exit(testutil.RunIsolated(m))
}

func serveForTest(network, addr string) {
	l, err := net.Listen(network, addr)
	if err != nil {
		os.Exit(1)
	}
	_, _ = os.Stdout.WriteString(l.Addr().String() + "\n")
	var held []net.Conn
	for {
		c, err := l.Accept()
		if err != nil {
			os.Exit(len(held))
		}
		_, _ = c.Write([]byte("hi\n"))
		held = append(held, c)
	}
}
