# trp

[![Go Reference](https://pkg.go.dev/badge/tuios.dev/trp.svg)](https://pkg.go.dev/tuios.dev/trp)

`tuios.dev/trp` is the tuios remote protocol (TRP) in Go. A tuios client and a
tuios server use TRP to talk across a network.

TRP is a draft. It is experimental. The wire format can change without notice.

## Packages

- `frame` reads and writes frames. A frame is a varint type, a varint length
  and a body. The body is at most 1 MiB.
- `msg` holds the messages of `proto/tuios.proto`. Each message encodes to
  the protobuf wire format and decodes from it.
- `wire` is the runtime of the generated code.
- `cmd/trpgen` generates the code in `msg` from the schema.
- `conform` and `cmd/trpconform` run the conformance suite in
  `testdata/vectors` against the adapter of any SDK.
- `sdk/python` is the Python SDK. It is not a Go package. See its
  [README](sdk/python/README.md).
- `sdk/rust` is the Rust SDK. It is not a Go package. See its
  [README](sdk/rust/README.md).
- `sdk/typescript` is the TypeScript SDK, for Node and browsers. It is not a
  Go package. See its [README](sdk/typescript/README.md).
- `relay` is the relay protocol (trp-relay/1): a server that passes QUIC
  packets between peers by node id, and its client. It is experimental. The
  schema is `proto/relay.proto`.
- `reach` is a `net.PacketConn` over relays and direct UDP paths. QUIC runs on
  it to reach a peer by its node id: `transport.Listener.ServePacket` on a server,
  `transport.Dialer.DialPacket` on a client. It is experimental.

The schema is `proto/tuios.proto`. Any protobuf library can read and write
the messages. The generated Go code makes the same bytes as the official Go
runtime, and the tests check it against that runtime.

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

## Encode and decode a message

```go
in := &msg.Input{Seq: 1, Data: []byte("ls\r")}
buf = in.AppendProto(buf[:0])
err := w.WriteFrame(frame.Type(in.FrameType()), buf)

var out msg.Input
err = out.UnmarshalAlias(f.Body) // out points into f.Body
```

## Generate the code

```sh
go generate ./msg           # after a change to proto/tuios.proto
go generate ./internal/pb   # the reference code for the tests; needs protoc
```
