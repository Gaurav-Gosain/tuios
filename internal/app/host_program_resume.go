package app

import (
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"tuios.dev/progresume"
)

type hostResume struct {
	token              string
	reported           bool
	session, onMachine string
	bin                string
}

func (m *OS) hostResumeArgv() []string {
	if m.hostResume.bin == "" {
		bin, err := os.Executable()
		if err != nil {
			return nil
		}
		m.hostResume.bin = bin
	}
	argv := []string{m.hostResume.bin}
	if name := serverscope.Name(); name != "" {
		argv = append(argv, "--server", name)
	}
	argv = append(argv, "attach")
	if m.AttachedHost != "" {
		argv = append(argv, "--host", m.AttachedHost)
	}
	return append(argv, "--", m.SessionName)
}

func (m *OS) hostResumeOn() bool {
	return m.hostResume.token != "" && m.Client == ClientLocal && m.IsDaemonSession &&
		!m.LearnMode && !m.quitting && m.SessionName != ""
}

func (m *OS) hostResumeAfter() tea.Cmd {
	if !m.hostResumeOn() {
		return nil
	}
	h := &m.hostResume
	if h.reported && h.session == m.SessionName && h.onMachine == m.AttachedHost {
		return nil
	}
	argv := m.hostResumeArgv()
	if len(argv) == 0 {
		return nil
	}
	h.reported, h.session, h.onMachine = true, m.SessionName, m.AttachedHost
	return tea.Raw(progresume.Sequence(progresume.Message{PID: os.Getpid(), Time: time.Now().Unix(), Argv: argv}, m.hostResume.token))
}

// HostResumeClear is the clear report for a client the person ended on
// purpose, or "" when there is nothing to clear or the client ended for
// another reason. The caller writes it to the client's terminal once the
// program has stopped.
func (m *OS) HostResumeClear() string {
	if m.hostResume.token == "" || !m.hostResume.reported || !m.quitting {
		return ""
	}
	if m.ExitReason != ExitNormal && m.ExitReason != ExitSessionKilled {
		return ""
	}
	m.hostResume.reported = false
	return progresume.Sequence(progresume.Message{PID: os.Getpid(), Time: time.Now().Unix(), Clear: true}, m.hostResume.token)
}

// TakeHostResumeToken returns the OSC 7577 token the terminal gave this
// process, and removes it from the environment, so nothing this process
// starts can report with it. "" when there is none or it is not a valid
// token.
func TakeHostResumeToken() string {
	tok := os.Getenv(progresume.TokenEnv)
	_ = os.Unsetenv(progresume.TokenEnv)
	if !progresume.ValidToken(tok) {
		return ""
	}
	return tok
}
