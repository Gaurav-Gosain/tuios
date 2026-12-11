package main

import (
	"os"
	"path/filepath"
	"testing"

	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
)

func TestThePinIsKeptWhereTheLinkLooks(t *testing.T) {
	cases := []struct {
		name string
		hc   config.HostConfig
		port int
	}{
		{"plain machine", config.HostConfig{Addr: "me@build"}, trpclient.DefaultPort},
		{"ssh port in addr", config.HostConfig{Addr: "me@build:2222"}, trpclient.DefaultPort},
		{"ssh_config alias with trp_addr", config.HostConfig{Addr: "buildbox", TRPAddr: "build.example.net:7900"}, 7900},
		{"trp_addr without a port", config.HostConfig{Addr: "buildbox", TRPAddr: "build.example.net"}, trpclient.DefaultPort},
		{"ipv6", config.HostConfig{Addr: "me@[fd00::1]:2222"}, trpclient.DefaultPort},
	}
	for _, c := range cases {
		kept := pinAddr(c.hc, "", c.port)
		dialed := trpclient.LinkAddr(federation.Host{Addr: c.hc.Addr, TRPAddr: c.hc.TRPAddr})
		if kept != dialed {
			t.Errorf("ASSERTION: %s: tuios connect keeps the pin for %s, and the link looks it up for %s", c.name, kept, dialed)
		}
	}
	if got := trpclient.LinkAddr(federation.Host{Addr: "me@build:2222"}); got != "build:7878" {
		t.Errorf("ASSERTION: a link to me@build:2222 dials %s, want build:7878", got)
	}
}

func TestConnectByNameUsesTheKeptPinOfATRPHost(t *testing.T) {
	path, err := config.GetConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := config.SetHostInFile(path, "build", config.HostConfig{Addr: "me@build:2222", Transport: "trp"}); err != nil {
		t.Fatal(err)
	}
	pin := transport.PinOf([]byte("the server key"))
	if _, _, _, err := connectTarget("build", connectOptions{}); err == nil {
		t.Fatal("ASSERTION: a TRP host with no kept pin connected")
	}
	if err := trpclient.SavePin("build:7878", pin); err != nil {
		t.Fatal(err)
	}
	tg, got, save, err := connectTarget("build", connectOptions{})
	if err != nil || got != pin || save || tg.Addr() != "build:7878" {
		t.Fatalf("ASSERTION: tuios connect build gave %s %v save=%v %v, want build:7878 with the kept pin", tg.Addr(), got, save, err)
	}
	other := transport.PinOf([]byte("another key"))
	tg, got, save, err = connectTarget("build", connectOptions{addr: "build.example.net", pin: other.String()})
	if err != nil || got != other || !save || tg.Addr() != "build.example.net:7878" {
		t.Fatalf("ASSERTION: --pin with --addr gave %s %v save=%v %v, want build.example.net:7878 with the given pin, kept after the dial", tg.Addr(), got, save, err)
	}
	if kept, ok, _ := trpclient.LookupPin("build.example.net:7878"); ok {
		t.Fatalf("ASSERTION: the pin given with --pin was kept before the dial checked it: %v", kept)
	}
}

func TestHostsAddKeepsTheTRPTransport(t *testing.T) {
	path, err := config.GetConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := config.SetHostInFile(path, "build", config.HostConfig{Addr: "old", Transport: "trp", TRPAddr: "build.example.net:7900"}); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "ssh-ran")
	ssh := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\ntouch "+marker+"\nexit 255\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TUIOS_SSH", ssh)
	_ = runHostAdd("build", "new", hostAddFlags{})
	hosts, err := config.HostsInFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if h := hosts["build"]; h.Addr != "new" || h.Transport != "trp" || h.TRPAddr != "build.example.net:7900" {
		t.Errorf("ASSERTION: after hosts add: %+v, want the new address and the old transport and trp_addr", h)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("ASSERTION: hosts add tested a TRP host over ssh")
	}
}
