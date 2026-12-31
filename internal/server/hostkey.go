package server

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"os"
	"os/user"
	"path/filepath"
	"strings"

	gossh "golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

func ensureHostKey(path string) error {
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		return nil
	}
	if err := writeHostKey(path); err != nil {
		return errfmt.Errorf("generate host key: %w", err)
	}
	return nil
}

func writeHostKey(path string) error {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	block, err := gossh.MarshalPrivateKey(priv, "")
	if err != nil {
		return err
	}
	sshPub, err := gossh.NewPublicKey(pub)
	if err != nil {
		return err
	}
	if err := privateKeyDir(filepath.Dir(path)); err != nil {
		return err
	}
	pubPath := path + ".pub"
	if _, err := os.Stat(pubPath); err == nil {
		return errfmt.Errorf("ssh key %s already exists", pubPath)
	}
	if err := writeNewFile(path, pem.EncodeToMemory(block)); err != nil {
		return err
	}
	line := strings.TrimSpace(string(gossh.MarshalAuthorizedKey(sshPub))) + keyComment()
	return writeNewFile(pubPath, []byte(line))
}

func privateKeyDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() == 0o700 {
		return err
	}
	return os.Chmod(dir, 0o700) //nolint:gosec // a folder needs the execute bit
}

func writeNewFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the path the person names
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func keyComment() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	host, err := os.Hostname()
	if err != nil {
		return ""
	}
	return " " + u.Username + "@" + host + "\n"
}
