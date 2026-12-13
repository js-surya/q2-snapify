package main

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"testing"
	"time"
)

func TestSpotifyVolumeIsHeldAt100(t *testing.T) {
	var event soloEvent
	if err := json.Unmarshal([]byte(`{"type":"playback_state","status":"playing","volume":40}`), &event); err != nil {
		t.Fatal(err)
	}
	if !volumeNeedsReset(event, playbackOptions{}) {
		t.Fatal("Soloist restarts at volume 40; a scaled volume must be put back to 100")
	}
	if volumeNeedsReset(event, playbackOptions{SpotifyVolume: true}) {
		t.Fatal("with Follow Spotify volume chosen, Snapify leaves it alone")
	}
	for _, text := range []string{`{"type":"volume_changed","volume":100}`, `{"type":"playback_state"}`} {
		var e soloEvent
		json.Unmarshal([]byte(text), &e)
		if volumeNeedsReset(e, playbackOptions{}) {
			t.Fatal("no reset when the volume is 100 or not reported:", text)
		}
	}
	var changed soloEvent
	json.Unmarshal([]byte(`{"type":"volume_changed","volume":65}`), &changed)
	if !volumeNeedsReset(changed, playbackOptions{}) {
		t.Fatal("volume_changed events are checked too")
	}
}

func samples32(values ...int32) []byte {
	b := make([]byte, 0, 4*len(values))
	for _, v := range values {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	return b
}

func TestSampleDepthCheck(t *testing.T) {
	var d depthCheck
	if d.label() != "" {
		t.Fatal("nothing heard yet")
	}
	d.add(samples32(0, 0))
	if d.label() != "" {
		t.Fatal("silence says nothing about depth")
	}
	d.add(samples32(0x12340000, -0x56780000))
	if d.label() != "16-bit · unaltered" {
		t.Fatal(d.label())
	}
	d.add(samples32(0x12345600))
	if d.label() != "24-bit · unaltered" {
		t.Fatal(d.label())
	}
	d.add(samples32(0x12345601))
	if d.label() != "Altered · not bit-perfect" {
		t.Fatal(d.label())
	}
	d.add(samples32(0x10000))
	if d.label() != "Altered · not bit-perfect" {
		t.Fatal("the highest result seen stays until reset")
	}
	d.reset()
	if d.label() != "" {
		t.Fatal("a new track starts over")
	}
	// A chunk boundary may split a sample; only whole samples are read.
	d.add([]byte{0, 0, 0x34})
	d.add([]byte{0x12})
	if d.label() != "16-bit · unaltered" {
		t.Fatal("split sample:", d.label())
	}
}

type latencyOutput struct{ testOutput }

func (latencyOutput) Latency() time.Duration { return 42 * time.Millisecond }

func TestCheckedOutputKeepsSinkLatency(t *testing.T) {
	var out io.WriteCloser = checkedOutput{&latencyOutput{}, new(depthCheck)}
	sink, ok := out.(interface{ Latency() time.Duration })
	if !ok || sink.Latency() != 42*time.Millisecond {
		t.Fatal("the depth check must not hide the sink delay used for the lyric position")
	}
}

func TestBitPerfectRows(t *testing.T) {
	rows := bitPerfectRows(playbackOptions{}, "24-bit · unaltered")
	if len(rows) != 4 || rows[0].Subtitle != "24-bit · unaltered" || rows[1].Subtitle != "Held at 100% · bit-perfect" {
		t.Fatalf("%+v", rows)
	}
	rows = bitPerfectRows(playbackOptions{SpotifyVolume: true}, "")
	if rows[0].Subtitle != "Nothing playing yet" || rows[1].Subtitle != "Follows Spotify" {
		t.Fatalf("%+v", rows)
	}
	var s settings
	if setSpotifyVolume(&s, "follow") != nil || !s.Audio.SpotifyVolume || setSpotifyVolume(&s, "hold") != nil || s.Audio.SpotifyVolume {
		t.Fatal("hold/follow should switch the setting")
	}
	if setSpotifyVolume(&s, "loud") == nil {
		t.Fatal("unknown choices are refused")
	}
}

// Encore announces a new track about a second before its audio reaches the Q2, and a skip or a
// track change may fade the old one out: the first seconds after a track change are not measured.
func TestDepthCheckSkipsATrackChangesFirstSeconds(t *testing.T) {
	var d depthCheck
	d.add(samples32(0x12340000))
	d.startTrack()
	fade := make([]byte, depthGraceBytes)
	for i := 0; i < len(fade); i += 4 {
		binary.LittleEndian.PutUint32(fade[i:], 0x12345601) // scaled: a fade or the old track
	}
	d.add(fade[:len(fade)/2])
	d.add(fade[len(fade)/2:])
	if d.label() != "" {
		t.Fatalf("the grace period was measured: %q", d.label())
	}
	d.add(samples32(0x12340000, 0x00010000))
	if d.label() != "16-bit · unaltered" {
		t.Fatalf("after the grace period: %q", d.label())
	}
	d.add(samples32(0x12345601))
	if d.label() != "Altered · not bit-perfect" {
		t.Fatal("a scaled sample after the grace period still counts")
	}
}
