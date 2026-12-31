package term

import (
	"os"

	"golang.org/x/sys/windows"
)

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
	restoreScreen := func() {
		_ = windows.SetConsoleMode(handle, mode)
		_ = screen.Close()
	}
	if IsTerminal(os.Stdin) {
		return os.Stdin, screen, restoreScreen, nil
	}
	input, err = os.OpenFile("CONIN$", os.O_RDWR, 0)
	if err != nil {
		restoreScreen()
		return nil, nil, nil, err
	}
	return input, screen, func() {
		_ = input.Close()
		restoreScreen()
	}, nil
}
