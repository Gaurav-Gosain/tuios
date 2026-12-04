// Package pb is the official protobuf Go code for proto/tuios.proto. Tests
// use it as the reference that the trpgen codec must match byte for byte.
package pb

//go:generate protoc --proto_path=../../proto --go_out=. --go_opt=paths=source_relative "--go_opt=Mtuios.proto=tuios.dev/trp/internal/pb;pb" tuios.proto
//go:generate go run golang.org/x/tools/cmd/goimports@v0.52.0 -w tuios.pb.go
