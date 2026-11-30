# 24-bit audio validation

Validated on a Raspberry Pi 5 running Encore in Docker and a physical Shanling
Q2 using Snapify's wired-headphone backend. The custom image uses Snapcast
0.35.0, source commit `f12373479243e93a97237592d6a3703539ec41d5`, with the
included PipeWire sample-format patch. The server build was tested on arm64.

## Fault reproduction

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

## Live 24-bit stream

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

See [the setup guide](lossless-audio.md) for configuration and rollback.
