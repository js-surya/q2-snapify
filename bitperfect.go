package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

// volumeNeedsReset reports a Spotify volume below 100 while Snapify holds it
// there. Soloist scales samples by its volume and restarts at 40, so the Q2's
// own volume is the only one that should change for bit-perfect playback.
func volumeNeedsReset(e soloEvent, p playbackOptions) bool {
	return !p.SpotifyVolume && e.Volume != nil && *e.Volume != 100
}

// depthCheck reads 32-bit samples as they reach the decoder. 16-bit music has
// empty low 16 bits, 24-bit music an empty low byte; anything else was scaled
// or processed on the way (volume, normalization, a lossy source).
type depthCheck struct {
	mu    sync.Mutex
	carry []byte
	heard bool
	bits  int // 16, 24 or 32 (altered)
	skip  int // bytes still to pass unmeasured after a track change
}

// depthGraceBytes is four seconds of 44.1 kHz stereo 32-bit audio. Encore names the new track
// about a second before its audio arrives, and a skip or track change may fade the old one out:
// those samples are scaled, and would mark a bit-perfect track altered.
const depthGraceBytes = 4 * 44100 * 2 * 4

func (d *depthCheck) add(b []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.skip > 0 {
		n := min(d.skip, len(b))
		b, d.skip = b[n:], d.skip-n
	}
	if len(d.carry) > 0 {
		need := 4 - len(d.carry)
		if len(b) < need {
			d.carry = append(d.carry, b...)
			return
		}
		d.sample(binary.LittleEndian.Uint32(append(d.carry, b[:need]...)))
		b, d.carry = b[need:], d.carry[:0]
	}
	whole := len(b) / 4 * 4
	// Once altered, the result cannot change until reset: skip the scan.
	for i := 0; i < whole && d.bits < 32; i += 4 {
		d.sample(binary.LittleEndian.Uint32(b[i:]))
	}
	d.carry = append(d.carry, b[whole:]...)
}

func (d *depthCheck) sample(v uint32) {
	if v == 0 {
		return
	}
	d.heard = true
	switch {
	case v&0xff != 0:
		d.bits = 32
	case v&0xffff != 0:
		d.bits = max(d.bits, 24)
	default:
		d.bits = max(d.bits, 16)
	}
}

func (d *depthCheck) reset() {
	d.mu.Lock()
	d.carry, d.heard, d.bits, d.skip = d.carry[:0], false, 0, 0
	d.mu.Unlock()
}

// startTrack starts over for a new track, leaving its first depthGraceBytes unmeasured.
func (d *depthCheck) startTrack() {
	d.reset()
	d.mu.Lock()
	d.skip = depthGraceBytes
	d.mu.Unlock()
}

func (d *depthCheck) label() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case !d.heard:
		return ""
	case d.bits >= 32:
		return "Altered · not bit-perfect"
	case d.bits == 24:
		return "24-bit · unaltered"
	default:
		return "16-bit · unaltered"
	}
}

// receivedDepth describes the current track as it reached the Q2.
var receivedDepth depthCheck

type checkedOutput struct {
	io.WriteCloser
	check *depthCheck
}

func (o checkedOutput) Write(b []byte) (int, error) {
	o.check.add(b)
	return o.WriteCloser.Write(b)
}

// Latency passes on the sink delay that the buffer uses for the shown position.
func (o checkedOutput) Latency() time.Duration {
	if sink, ok := o.WriteCloser.(interface{ Latency() time.Duration }); ok {
		return sink.Latency()
	}
	return 0
}

// bitPerfectRows lead Playback preferences: what the current track looked like
// on arrival, and whether Spotify's volume may scale it.
func bitPerfectRows(p playbackOptions, receiving string) []q2spot.Row {
	if receiving == "" {
		receiving = "Nothing playing yet"
	}
	volume := "Held at 100% · bit-perfect"
	if p.SpotifyVolume {
		volume = "Follows Spotify"
	}
	return []q2spot.Row{info("Receiving", receiving), info("Spotify volume", volume),
		action("spotify-volume", "Hold at 100% (bit-perfect)", "hold"), action("spotify-volume", "Follow Spotify volume", "follow")}
}

func setSpotifyVolume(s *settings, choice string) error {
	switch choice {
	case "hold":
		s.Audio.SpotifyVolume = false
	case "follow":
		s.Audio.SpotifyVolume = true
	default:
		return errors.New("Choose how Spotify volume works")
	}
	return nil
}

// recentDepth is the depth label from the playing adapter's report, if fresh.
func recentDepth() string {
	info, err := os.Stat("/tmp/q2-snapify.audio.json")
	if err != nil || time.Since(info.ModTime()) > 10*time.Second {
		return ""
	}
	var r streamReport
	if raw, err := os.ReadFile("/tmp/q2-snapify.audio.json"); err != nil || json.Unmarshal(raw, &r) != nil {
		return ""
	}
	return r.Depth
}
