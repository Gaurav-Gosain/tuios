package term

import (
	"os"

	"golang.org/x/sys/windows"
)

// The console has separate handles for reading keys and drawing the frame.
// Keep stdout free for the answer, even if the caller redirects it.
func openTerminal() (input, screen *os.File, restore func(), err error) {
	screen, err = os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, nil, err
	}
	handle := windows.Handle(screen.Fd())
	var mode uint32
	err = windows.GetConsoleMode(handle, &mode)
	if err == nil {
		err = windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	}
	if err != nil {
		_ = screen.Close()
		return nil, nil, nil, err
	}
	return os.Stdin, screen, func() {
		_ = windows.SetConsoleMode(handle, mode)
		_ = screen.Close()
	}, nil
}
