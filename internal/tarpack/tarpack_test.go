package tarpack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os/exec"
	"testing"
)

func makeTar(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{
			Typeflag: tar.TypeReg,
			Name:     name,
			Mode:     0o644,
			Size:     int64(len(body)),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUnpackGzipAndBzip2(t *testing.T) {
	want := map[string]string{"a.txt": "hello\n", "dir/b.txt": "world\n"}
	rawTar := makeTar(t, want)

	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write(rawTar); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	gotGz, err := Unpack(gz.Bytes())
	if err != nil {
		t.Fatalf("gzip Unpack: %v", err)
	}
	for k, v := range want {
		if string(gotGz[k]) != v {
			t.Fatalf("gzip %s = %q, want %q", k, gotGz[k], v)
		}
	}

	cmd := exec.Command("bzip2", "-9", "-c")
	cmd.Stdin = bytes.NewReader(rawTar)
	bz, err := cmd.Output()
	if err != nil {
		t.Fatalf("bzip2: %v", err)
	}
	gotBz, err := Unpack(bz)
	if err != nil {
		t.Fatalf("bzip2 Unpack: %v", err)
	}
	for k, v := range want {
		if string(gotBz[k]) != v {
			t.Fatalf("bzip2 %s = %q, want %q", k, gotBz[k], v)
		}
	}

	if _, err := Unpack(bz[:len(bz)/2]); err == nil {
		t.Fatal("expected error for truncated bzip2 archive")
	}
}
