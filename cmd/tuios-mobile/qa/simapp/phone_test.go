package simapp

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

type phone struct {
	t         *testing.T
	udid, app string
	log       string
}

func (p *phone) ctl(args ...string) {
	p.t.Helper()
	out, err := exec.Command("xcrun", append([]string{"devicectl"}, args...)...).CombinedOutput()
	if err != nil {
		p.t.Fatalf("devicectl %s: %v\n%s", strings.Join(args[:min(len(args), 3)], " "), err, out)
	}
}

func (p *phone) launch() {
	p.t.Helper()
	out, err := os.Create(p.log)
	if err != nil {
		p.t.Fatal(err)
	}
	cmd := exec.Command("xcrun", "devicectl", "device", "process", "launch", "--device", p.udid, "--terminate-existing", "--console", p.app)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		p.t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		_ = out.Close()
		close(ended)
	}()
	p.t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
		}
	})
}

func (p *phone) says() string {
	log, _ := os.ReadFile(p.log)
	return string(log)
}

func (p *phone) waits(what string, within time.Duration, find *regexp.Regexp) []string {
	p.t.Helper()
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if found := find.FindStringSubmatch(p.says()); found != nil {
			return found
		}
	}
	p.t.Fatalf("after %s, not yet: %s. The log of the app:\n%s", within, what, p.says())
	return nil
}

func (p *phone) put(name string, data []byte) {
	p.t.Helper()
	file := filepath.Join(p.t.TempDir(), name)
	if err := os.WriteFile(file, data, 0o600); err != nil {
		p.t.Fatal(err)
	}
	p.ctl("device", "copy", "to", "--device", p.udid, "--domain-type", "appDataContainer", "--domain-identifier", p.app,
		"--source", file, "--destination", "Library/Application Support/"+os.Getenv("TUIOS_PHONE_FILES")+"/"+name)
}

// TestPhoneAfterTheLock: on an iPhone of a person, how long the app runs after the
// side button locks it, and whether the Live Activity hears the end of the work.
// The person does two things, and the test says when. It takes no picture and
// reads nothing but the log of the app.
func TestPhoneAfterTheLock(t *testing.T) {
	p := &phone{t: t, udid: os.Getenv("TUIOS_PHONE"), app: os.Getenv("TUIOS_PHONE_APP"), log: filepath.Join(t.TempDir(), "log")}
	host := os.Getenv("TUIOS_PHONE_HOST")
	if p.udid == "" || p.app == "" || net.ParseIP(host) == nil {
		t.Skip("run-phone.sh runs this")
	}
	m := startMachine(t, paired)
	m.busy("billing-split")
	m.prompt("billing-split", "Move the payments out of the billing package.")
	p.launch()
	m.allow(p.waits("the app names its key", time.Minute, publicKey)[1])
	saved, err := json.Marshal([]map[string]string{{"name": "devbox", "addr": m.listenOn(host), "user": "qa", "command": "tuios", "device": "phone"}})
	if err != nil {
		t.Fatal(err)
	}
	p.put("machines.json", saved)
	p.put("settings.json", []byte(`{"Notifications": true, "FitPanes": true, "NotifyAsked": true}`))
	p.launch()

	tell := func(words string) { t.Logf("\n\n    ON THE IPHONE: %s\n", words) }
	tell("allow the local network when iOS asks. Then touch billing-split.")
	p.waits("the card starts", 5*time.Minute, regexp.MustCompile("live card: works"))
	tell("press the side button one time. Then leave the iPhone alone for a minute.")
	p.waits("the app leaves the screen", 5*time.Minute, regexp.MustCompile("presence: away"))
	left := time.Now()
	time.Sleep(8 * time.Second)
	m.finish("billing-split", "All 42 tests pass.")
	time.Sleep(time.Until(left.Add(50 * time.Second)))

	awake := regexp.MustCompile(`awake for (\d+) s`).FindAllStringSubmatch(p.says(), -1)
	last := "0"
	if len(awake) > 0 {
		last = awake[len(awake)-1][1]
	}
	t.Logf("the last sign of the app came %s s after the lock. Its log:\n%s", last, p.says())
	if !strings.Contains(p.says(), "live card: ended") {
		t.Fatal("the Live Activity did not hear the end of the work")
	}
}
