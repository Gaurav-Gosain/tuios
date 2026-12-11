package main

import (
	"os"
	"path/filepath"
	"testing"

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
