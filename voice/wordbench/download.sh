#!/bin/sh
set -eu
base=https://huggingface.co/rhasspy/piper-voices/resolve/8d2c956a41f53fda9e69322732b123196795ab29/en
for model in US/joe GB/alba US/mike US/kristin US/ljspeech; do
    name=${model#*/}
    url=$base/en_$model/medium
    for ext in onnx.json onnx; do
        file=en_${model%/*}-$name-medium.$ext
        if [ ! -s "$file" ]; then
            curl -fsSL --retry 3 "$url/$file" -o "$file.part"
            mv "$file.part" "$file"
        fi
    done
    curl -fsSL --retry 3 "$url/MODEL_CARD" -o "$name.card"
done
