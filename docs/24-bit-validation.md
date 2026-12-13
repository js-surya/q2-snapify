# 24-bit audio validation

The current setup sends 44.1 kHz, 32-bit PCM from Encore's stock image: see
[32-bit PCM path](#32-bit-pcm-path-december-2026). The sections after it
describe the earlier setup, a patched Snapserver sending 24-bit FLAC, and the
Snapcast fault that made the patch necessary.

## 32-bit PCM path (December 2026)

Tested on the same Raspberry Pi 5 and Q2, with Encore's stock image, the
44.1 kHz clock and sink files, and the template line
`sampleformat=44100:32:2&codec=pcm`.

Snapcast's output was compared with the float samples Soloist sent into
PipeWire, converted to 32-bit integers:

| Stream | Samples compared | Mismatches |
|---|---:|---:|
| 32-bit PCM, stock Snapserver | 530,964 | **0** |
| 32-bit FLAC, stock Snapserver | 532,224 | **0** |
| 32-bit FLAC, patched Snapserver | 529,920 | **0** |

In the PCM capture of a 24-bit track, every sample's lowest byte was zero and
0.4% had all of the lowest 16 bits zero: 24-bit audio, unchanged. Snapcast's
32-bit path doesn't have the 24-bit fault described below.

On the Q2, the firmware's FFmpeg 4.2 converted raw 32-bit PCM to the DAC's
24-bit format with identical output (matching checksums). It produced no audio
from 32-bit FLAC, which is why the wire format is PCM. The DAC ran at
S24_LE, 44.1 kHz.

Two Soloist settings change samples and were found this way:

- **Loudness normalization**, on by default, scaled one test track by 0.69 at
  100% volume. With `audio.normalize_v2=false`, captures were bit-exact.
- **Volume**: Soloist restarts at 40%. Below 100%, samples are scaled.
  Snapify now holds it at 100%.

In live playback, Snapify's per-track check reported "24-bit · unaltered" for
a 24-bit track. Setting Spotify's volume to 50% from another client for under
a second changed the report to "Altered · not bit-perfect", and Snapify put
the volume back to 100% within about a second.

The same limits apply as below: this shows Soloist's output reached the Q2
unchanged. It does not identify Spotify's source file or measure the analogue
output.

## Earlier setup: patched Snapserver, 24-bit FLAC

The patched build's files are no longer in the main branch. The git tag
`legacy-patched-server` has them.

Validated on a Raspberry Pi 5 running Encore in Docker and a physical Shanling
Q2 using Snapify's wired-headphone backend. The custom image uses Snapcast
0.35.0, source commit `f12373479243e93a97237592d6a3703539ec41d5`, with the
included PipeWire sample-format patch. The server build was tested on arm64.

### Fault reproduction

Two temporary Snapservers captured the same playing sink simultaneously,
one at 44,100 Hz/16-bit and one at 44,100 Hz/24-bit. These diagnostic servers
listened on loopback and did not replace the live server.

| Capture | Decoded duration | Clipped samples |
|---|---:|---:|
| Stock 16-bit | 7.993 seconds | 0% |
| Stock 24-bit | 6.008 seconds | 99.104% |
| Patched 16-bit | 8.020 seconds | 0% |
| Patched 24-bit | 7.993 seconds | 0% |

The capture windows were approximately eight seconds. The stock reader
negotiated `S24LE`, while the patched reader negotiated `S24_32LE`, matching
Snapcast's four-byte input sample layout. Changing that request removed the
clipping and incorrect duration in this test.

### Live 24-bit stream

After applying the custom image and 44.1 kHz clock/sink settings, the active
graph reported:

| Stage | Format | Rate |
|---|---|---:|
| Soloist source | F32LE stereo | 44,100 Hz |
| PipeWire null sink | F32P stereo | 44,100 Hz |
| Snapserver capture | S24_32LE stereo | 44,100 Hz |
| Snapcast transport | FLAC, 24-bit stereo | 44,100 Hz |
| Q2 hardware PCM | ALSA S24_LE stereo | 44,100 Hz |

Both the running graph clock and the null sink's format were checked. A clock
override alone had left the null sink's format at 48 kHz, so the final image
also sets `audio.rate = 44100` in its sink definition.

Independent captures from the live server and Q2 were decoded and aligned.
The Q2 capture was decoded with both the Q2's installed FFmpeg and the Mac's
FFmpeg to check the actual device decoder.

- Overlap compared: 351,360 stereo frames, or 7.967 seconds.
- Differing bytes in the aligned decoded PCM: **0**.
- Q2 decoder output versus Mac decoder for the entire Q2 capture: **identical**.
- Clipped samples in the compared segment: **0%**.
- Samples with nonzero bits below 16-bit precision: 699,697 of 702,720.
- Aligned PCM SHA-256: `327dd561764455ae26a483fba5a029e47585a0b435d72d2e166c06edbc2263b2`.

This verifies preservation of that 24-bit stream segment through the tested
transport and decoder. It does not identify Spotify's original per-track
codec or resolution, nor measure the analogue DAC output. The lower-bit test
shows that the compared stream was not simply reduced to 16-bit in transport;
it is not evidence of the original track's bit depth.

One approximately 76 ms ALSA underrun was logged during the diagnostic session,
which included an additional on-device decode alongside playback. Its cause
was not isolated. After removing the diagnostic load, a 15-second observation
found no additional underruns and ALSA remained running. This is a functional
test, not a long-duration stability result.

The live service was recreated from the saved Compose configuration, keeping
Encore's config, pairing and cache volumes. No Q2 app or firmware binary was
changed. Temporary recorded audio and diagnostic processes were removed.

See [server setup](server-setup.md) for the current configuration.
