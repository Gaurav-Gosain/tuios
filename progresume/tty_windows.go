package progresume

import (
	"io"
	"os"
)

func openTTY() (io.Writer, error) {
	return os.OpenFile("CONOUT$", os.O_WRONLY, 0)
}
