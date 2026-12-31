# English coding dictation

The test uses generated speech. It never opens an audio device.
Use Python 3.12 and the TinyASR build from [Offline speech](../README.md).
Set the C compiler and linker flags from that guide.
Set MODELS to the folder with the two verified model files.

Run the following commands from the repository root.
Use a private folder outside Git for audio and results.

```sh
ROOT=$PWD
DATA=$(mktemp -d)
go build -p 2 -tags tinyasr -o "$DATA/decode" ./voice/wordbench
go build -p 2 -o "$DATA/score" ./voice/wordbench/score
cd "$DATA"
python3.12 -m venv venv
venv/bin/python -m pip install piper-tts==1.9.3 onnxruntime==1.32.0 numpy==2.6.0 scipy==1.18.1
sh "$ROOT/voice/wordbench/download.sh"
venv/bin/python "$ROOT/voice/wordbench/corpus.py"
./decode "$MODELS"
./score > results
tail -8 results
cd "$ROOT"
WORD_BENCH="$DATA" go test -p 2 ./voice/wordbench/score -bench Recordings -benchmem
```

Each of five voices reads the same 150 [requests](requests.txt).
Each voice reads 25 requests per condition. The conditions rotate across speakers.
The script divides the 200 English controls among speakers.
Twenty controls include ambiguous words. Ten subjects and eighteen predicates supply the other 180.
Use `corpus.py --full` to generate all six conditions for every request and voice.
Use a fresh folder when you change the scripts or models. The scripts skip existing results.

Piper uses length scales of 1/0.85, 1 and 1/1.15. Both synthesis noise parameters are zero.
A seeded generator mixes filtered noise and a 105 Hz tone with short bursts of decaying noise.
These simulate a fan and keystrokes. The combined noise gives a signal-to-noise ratio of 24 or 12 dB.
Each PCM file contains signed 16-bit little-endian mono samples at 16 kHz.
Each JSON file gives the spoken form, reference, speaker, speed and noise level.

The decoder uses 20 ms blocks and a beam width of four. Two workers share one model.
Each clip gets a normal pass and a pass with vocabulary hints at 1.3.
The same example project and tools apply to every clip, including the controls.
The reranker compares the final text, last partial text and final text with hints.
Each vocabulary token earns three points. Each edit from the normal result costs one point.
Ties favor the normal result. The phone uses only the normal pass and local corrections.

The score uses total word edits divided by reference words.
It ignores case and outer sentence punctuation. It counts line breaks, internal dots, slashes and flag prefixes.
The last columns count changed clips and clips with more edits than the normal result.
The benchmark builds the vocabulary and corrects one transcript per operation.

## Voice credits

The [Piper repository](https://huggingface.co/rhasspy/piper-voices/tree/8d2c956a41f53fda9e69322732b123196795ab29/en) supplies the medium models.
The download script saves the model cards. The following licenses describe the source recordings.

- Joe and Mike use [OHF Voice recordings](https://github.com/OHF-Voice/voice-datasets) under CC0.
- Kristin uses public domain [LibriVox](https://librivox.org) recordings.
- LJSpeech uses the public domain [LJ Speech Dataset](https://keithito.com/LJ-Speech-Dataset/).
- Alba uses the [University of Edinburgh dataset](https://datashare.ed.ac.uk/handle/10283/3270) under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).

The script generates new speech, changes its speed, resamples it and adds noise.
The patches contain no models or audio.
