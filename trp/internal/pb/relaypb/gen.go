// Package relaypb is the official protobuf Go code for proto/relay.proto.
// Tests use it as the reference that the codec of trp/relay must match.
package relaypb

//go:generate protoc --proto_path=../../../proto --go_out=. --go_opt=paths=source_relative "--go_opt=Mrelay.proto=tuios.dev/trp/internal/pb/relaypb;relaypb" relay.proto
//go:generate go run golang.org/x/tools/cmd/goimports@v0.52.0 -w relay.pb.go
