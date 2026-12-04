# trp

[![Go Reference](https://pkg.go.dev/badge/tuios.dev/trp.svg)](https://pkg.go.dev/tuios.dev/trp)

`tuios.dev/trp` is the tuios remote protocol (TRP) in Go. A tuios client and a
tuios server use TRP to talk across a network.

TRP is a draft. It is experimental. The wire format can change without notice.

## Packages

- `frame` reads and writes frames. A frame is a varint type, a varint length
  and a body. The body is at most 1 MiB.

## Install

```sh
go get tuios.dev/trp
```

## Read and write frames

```go
w := frame.NewWriter(stream)
if err := w.WriteFrame(frame.TypePing, nil); err != nil {
	return err
}

r := frame.NewReader(stream)
for {
	f, err := r.Next()
	if err != nil {
		return err
	}
	switch f.Type {
	case frame.TypePaneOutput:
		render(f.Body)
	default:
		// Skip a frame of a type this reader does not know.
	}
}
```

The package uses only the standard library.
