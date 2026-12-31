# Offline speech

Import `github.com/Gaurav-Gosain/tuios/voice` from a Go program. The package has no UI or microphone dependency.

Use the [TinyASR C library](https://github.com/dkaraush/tinyasr/tree/c2e03f26442ab2e4b9e14c3919a85eede2f86d84) at API version 10. Build it outside the application.

```sh
git clone https://github.com/dkaraush/tinyasr.git --filter=blob:none --no-checkout tinyasr
cd tinyasr
git sparse-checkout init --cone
git sparse-checkout set src include
git checkout --detach c2e03f26442ab2e4b9e14c3919a85eede2f86d84
export ASR="$PWD"
cargo build --release --features c-api
export CGO_CFLAGS="-I$ASR/include"
export CGO_LDFLAGS="-L$ASR/target/release"
```

Return to your Go module. Build with cgo and `-tags tinyasr`. Other builds return `voice.ErrUnavailable`.

Call `store.Install(ctx)` after the user accepts a 35.4 MB download. Use a private directory.
The store checks the compressed and unpacked files against fixed SHA-256 digests. Each file replaces its predecessor only after verification.
The [model pack](https://huggingface.co/TelegramMessenger/TinyASR/tree/0b8ad96c026b90e3d47e20fa2b3d7b0c87a68239/models) supports English, Russian and Ukrainian. Use en, ru or uk.

```go
func transcribe(dir, lang string, blocks <-chan []float32, show func(voice.Text)) (string, error) {
    stream, err := voice.Store(dir).Open(lang)
    if err != nil {
        return "", err
    }
    defer stream.Close()
    for pcm := range blocks {
        t, err := stream.Push(pcm)
        if err != nil {
            return "", err
        }
        show(t)
    }
    t, err := stream.Finish()
    return t.String(), err
}
```

Use 16 kHz mono float32 samples in the range −1 to 1. Send 320 samples per block for 20 ms updates.
Replace the displayed text with each snapshot. The `Open` part can change. Call `Close` without `Finish` to cancel.

## Android arm64

Use Rust with the aarch64-linux-android target and the Android NDK. From the mobile module, run the following commands.

```sh
cargo build --manifest-path "$ASR/Cargo.toml" --target aarch64-linux-android --release --features c-api
export CGO_CFLAGS="-I$ASR/include"
export CGO_LDFLAGS="-L$ASR/target/aarch64-linux-android/release"
GOWORK=off GOFLAGS=-tags=tinyasr go tool mygo build -platform android/arm64 .
```

The app includes the license texts and the engine. It downloads the models separately. See [NOTICE](NOTICE).
