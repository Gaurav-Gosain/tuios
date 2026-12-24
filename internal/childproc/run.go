package childproc

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

// Run is cmd.Run for a program whose exit status decides the result.
//
// cmd.Run with a WaitDelay fails a program that ended well when its output is
// not read to the end within the delay. That happens when the machine stands
// still for longer than the delay as the program ends: the delay is over
// before the last output is read. Run reads what the program wrote before it
// stops waiting for the output to close.
func Run(cmd *exec.Cmd) error {
	return runWithin(cmd, gitWaitDelay)
}

func runWithin(cmd *exec.Cmd, delay time.Duration) error {
	var readers, writers []*os.File
	closeAll := func(files []*os.File) {
		for _, f := range files {
			_ = f.Close()
		}
	}
	defer func() { closeAll(readers) }()
	read := make(chan error, 2)
	for _, to := range []*io.Writer{&cmd.Stdout, &cmd.Stderr} {
		if _, isFile := (*to).(*os.File); *to == nil || isFile {
			continue
		}
		r, w, err := os.Pipe()
		if err != nil {
			closeAll(writers)
			return err
		}
		readers, writers = append(readers, r), append(writers, w)
		dst := *to
		*to = w
		defer func() { *to = dst }()
		go func() {
			_, err := io.Copy(dst, r)
			read <- err
		}()
	}
	err := cmd.Start()
	closeAll(writers)
	if err == nil {
		err = cmd.Wait()
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	late := time.NewTimer(delay)
	defer late.Stop()
	for left := len(readers); left > 0; {
		select {
		case rerr := <-read:
			left--
			if err == nil && rerr != nil && !errors.Is(rerr, os.ErrDeadlineExceeded) && !errors.Is(rerr, os.ErrClosed) {
				err = rerr
			}
		case <-late.C:
			for _, r := range readers {
				if r.SetReadDeadline(time.Now().Add(delay)) != nil {
					_ = r.Close()
				}
			}
		}
	}
	return err
}
