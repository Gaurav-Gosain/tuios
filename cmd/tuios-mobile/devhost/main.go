// Command devhost is an SSH server for trying tuios-mobile against a
// scratch tuios daemon, without touching the computer's own sshd or its
// authorized_keys. Each session it accepts runs "tuios stdio-proxy --as
// DEVICE", the command that tuios pair forces for a phone's key, whatever
// the client asks to run. A key with a command of its own in authorized_keys,
// as tuios pair writes it, runs that command, as it does with sshd.
//
//	devhost -dir STATE -listen 127.0.0.1:2222 -tuios ./tuios -device phone
//
// It takes the keys in STATE/authorized_keys and keeps its host key in
// STATE/host_key, with the public part in STATE/host_key.pub. An Android emulator reaches 127.0.0.1 of the computer at
// 10.0.2.2.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

func main() {
	dir := flag.String("dir", ".", "state folder: host_key and authorized_keys")
	listen := flag.String("listen", "127.0.0.1:2222", "address to listen on")
	tuios := flag.String("tuios", "tuios", "the tuios binary to run")
	device := flag.String("device", "phone", "the name the link gives the phone (--as)")
	pair := flag.String("pair", "", "the pair id of the phone's key (--pair)")
	leash := flag.Bool("leash", false, "end when stdin ends, with the daemon of the environment, so that nothing of a test outlives it")
	most := flag.Duration("most", 0, "end after this long, also with -leash (0 is no limit)")
	flag.Parse()
	if (*leash || *most > 0) && os.Getenv("HOME") != *dir {
		log.Fatal("-leash and -most end the daemon, so HOME must be the folder of -dir")
	}
	proxy := []string{*tuios, "stdio-proxy", "--as", *device}
	if *pair != "" {
		proxy = append(proxy, "--pair", *pair)
	}

	end := func(why string) {
		log.Printf("%s, so the server and its daemon end", why)
		_ = exec.Command(*tuios, "kill-server").Run()
		os.Exit(0)
	}
	if *leash {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			end("the test is gone")
		}()
	}
	if *most > 0 {
		time.AfterFunc(*most, func() { end("the time is over") })
	}

	signer, err := hostKey(filepath.Join(*dir, "host_key"))
	if err != nil {
		log.Fatal(err)
	}
	conf := &ssh.ServerConfig{
		PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if command, ok := allowed(filepath.Join(*dir, "authorized_keys"), key); ok {
				return &ssh.Permissions{CriticalOptions: map[string]string{"force-command": command}}, nil
			}
			return nil, fmt.Errorf("key of %s is not in authorized_keys", meta.User())
		},
	}
	if err := os.WriteFile(filepath.Join(*dir, "host_key.pub"), ssh.MarshalAuthorizedKey(signer.PublicKey()), 0o644); err != nil {
		log.Fatal(err)
	}
	conf.AddHostKey(signer)
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("listening on %s, host key %s", ln.Addr(), ssh.FingerprintSHA256(signer.PublicKey()))
	for {
		nc, err := ln.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go serve(nc, conf, proxy)
	}
}

func hostKey(path string) (ssh.Signer, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		_, priv, gerr := ed25519.GenerateKey(rand.Reader)
		if gerr != nil {
			return nil, gerr
		}
		block, merr := ssh.MarshalPrivateKey(priv, "devhost")
		if merr != nil {
			return nil, merr
		}
		data = pem.EncodeToMemory(block)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(data)
}

// allowed reports whether the file at path holds key, and the command that it
// forces for it.
func allowed(path string, key ssh.PublicKey) (command string, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	want := key.Marshal()
	for len(data) > 0 {
		k, _, options, rest, err := ssh.ParseAuthorizedKey(data)
		if err != nil {
			return "", false
		}
		if string(k.Marshal()) == string(want) {
			for _, o := range options {
				if quoted, found := strings.CutPrefix(o, "command="); found {
					command = strings.ReplaceAll(strings.Trim(quoted, "\""), "\\\"", "\"")
				}
			}
			return command, true
		}
		data = rest
	}
	return "", false
}

func serve(nc net.Conn, conf *ssh.ServerConfig, proxy []string) {
	sc, chans, reqs, err := ssh.NewServerConn(nc, conf)
	if err != nil {
		log.Printf("%s: %v", nc.RemoteAddr(), err)
		return
	}
	defer sc.Close()
	log.Printf("%s signed in as %s", sc.RemoteAddr(), sc.User())
	if command := sc.Permissions.CriticalOptions["force-command"]; command != "" {
		proxy = []string{"/bin/sh", "-c", command}
	}
	go ssh.DiscardRequests(reqs)
	for nch := range chans {
		if nch.ChannelType() != "session" {
			_ = nch.Reject(ssh.UnknownChannelType, "only sessions")
			continue
		}
		ch, creqs, err := nch.Accept()
		if err != nil {
			continue
		}
		go session(ch, creqs, proxy)
	}
}

func session(ch ssh.Channel, reqs <-chan *ssh.Request, proxy []string) {
	defer ch.Close()
	for req := range reqs {
		if req.Type != "exec" {
			_ = req.Reply(false, nil)
			continue
		}
		var p struct{ Command string }
		_ = ssh.Unmarshal(req.Payload, &p)
		log.Printf("asked to run %q, running %s", strings.TrimSpace(p.Command), strings.Join(proxy, " "))
		_ = req.Reply(true, nil)
		cmd := exec.Command(proxy[0], proxy[1:]...)
		cmd.Stdin = ch
		cmd.Stdout = ch
		cmd.Stderr = ch.Stderr()
		status := uint32(0)
		if err := cmd.Run(); err != nil {
			log.Printf("stdio-proxy: %v", err)
			status = 1
			if ee, ok := err.(*exec.ExitError); ok {
				status = uint32(ee.ExitCode())
			}
		}
		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
		_, _ = io.Copy(io.Discard, ch)
		return
	}
}
