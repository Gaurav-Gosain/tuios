"""Generate local 16 kHz signed PCM. Run in an empty data directory after download.sh."""
import sys
import json
from pathlib import Path
import numpy as np
import onnxruntime as ort
from scipy.signal import resample_poly, lfilter
from piper_tts import PiperConfig, PiperVoice, SynthesisConfig

voices = ['joe', 'alba', 'mike', 'kristin', 'ljspeech']
speeds = [.85, 1., 1.15]
spoken = {
    'tuios': 'too ee oh ess', 'userID': 'camel case user I D',
    'StartServer': 'start server', 'parseConfig': 'parse config',
    'LoadFile': 'load file', 'README.md': 'read me dot em dee',
    'JSON': 'jay son', 'YAML': 'yam el', 'npm': 'en pee em',
    'test.json': 'test dot jay son', 'config.yaml': 'config dot yam el',
    'pytest': 'pie test', 'GitHub': 'git hub', 'curl': 'curl',
    r'\n': 'new line',
}


def say(token):
    return spoken.get(token, token.replace('--', 'dash dash ').replace(
        '/', ' slash ').replace('.', ' dot ').strip())


def plain():
    # Include words with both a technical and a common meaning.
    yield from """Take the main road home
The fan still runs at night
Open the main gate slowly
Please check the kitchen drawer
We will start a new line of work
The branch fell across the path
I saw a snake in the grass
The python lives in a glass tank
They took a shortcut through the park
Give me a call before dinner
The two of us can go together
Can you load the dishwasher
The server brought a fresh plate
We should go home soon
That is a good routine
Can the user identify the bird
She wore a polka dot dress
The wind made the flag move
We need a new line for fishing
Please start the car again""".splitlines()
    for who in ['The children', 'Our friends', 'My parents', 'Both teachers',
                'The neighbors', 'Two students', 'The musicians', 'My cousins',
                'The tourists', 'Our guests']:
        for what in ['missed the last train', 'came home before dark',
                     'saw a fox in the woods', 'left their bags outside',
                     'bought bread at the market', 'asked for more time',
                     'made soup for dinner', 'walked along the river',
                     'heard a dog bark', 'went swimming yesterday',
                     'found an old map', 'took pictures of the lake',
                     'enjoyed the show', 'watched the rain stop',
                     'waited by the door', 'forgot to bring towels',
                     'helped us paint the fence', 'rode bikes to school']:
            yield f'{who} {what}'


def mix(x, db, seed):
    rng = np.random.default_rng(seed)
    t = np.arange(len(x)) / 16000
    fan = lfilter([1], [1, -.94], rng.normal(size=len(x))) + np.sin(2*np.pi*105*t)
    keys = np.zeros(len(x))
    for i in rng.integers(0, len(x)-800, max(1, len(x)//5000)):
        keys[i:i+800] += rng.normal(size=800) * np.exp(-t[:800]*125)
    noise = fan/fan.std() + keys/keys.std()
    y = x + noise * (x.std()/noise.std()) * 10**(-db/20)
    return np.round(y * (32000/max(1, abs(y).max()))).astype('<i2')


def generate():
    requests = Path(__file__).with_name('requests.txt').read_text().splitlines()
    controls = list(plain())
    assert len(set(requests)) == 150 and len(set(controls)) == 200
    for v, name in enumerate(voices):
        model = next(Path('.').glob(f'en_*-{name}-medium.onnx'))
        config = PiperConfig.from_dict(json.loads(Path(str(model)+'.json').read_text()))
        opts = ort.SessionOptions()
        opts.intra_op_num_threads = 1
        opts.inter_op_num_threads = 1
        session = ort.InferenceSession(str(model), opts, providers=['CPUExecutionProvider'])
        voice = PiperVoice(session, config)
        for i, ref in enumerate(requests + controls[v::5]):
            text = ' '.join(map(say, ref.split())) if i < 150 else ref
            for k in range(6) if '--full' in sys.argv and i < 150 else [(i+v)%6]:
                speed, db = speeds[k%3], [24, 12][k//3]
                stem = Path(f'{name}-{i:03}-{k}')
                if stem.with_suffix('.json').exists():
                    continue
                cfg = SynthesisConfig(length_scale=1/speed, noise_scale=0, noise_w_scale=0)
                samples = np.concatenate([c.audio_float_array for c in voice.synthesize(text+'.', cfg)])
                x = resample_poly(samples, 320, 441)
                mix(x, db, 10000*v+10*i+k).tofile(stem.with_suffix('.pcm'))
                meta = dict(voice=name, plain=i>=150, ref=ref.replace(r'\n', '\n'),
                            spoken=text, speed=speed, snr=db)
                stem.with_suffix('.json').write_text(json.dumps(meta))
        print(name, flush=True)


if __name__ == '__main__':
    generate()
