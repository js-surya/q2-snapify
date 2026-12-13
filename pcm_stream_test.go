package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

// snapcastWAVHeader matches the 44-byte header Snapcast 0.35 sends for codec=pcm
// (captured from a stock server at 44100:32:2).
func snapcastWAVHeader(rate, bits, channels int) []byte {
	h := make([]byte, 44)
	copy(h, "RIFF")
	binary.LittleEndian.PutUint32(h[4:], 36)
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1)
	binary.LittleEndian.PutUint16(h[22:], uint16(channels))
	binary.LittleEndian.PutUint32(h[24:], uint32(rate))
	binary.LittleEndian.PutUint32(h[28:], uint32(rate*channels*bits/8))
	binary.LittleEndian.PutUint16(h[32:], uint16(channels*bits/8))
	binary.LittleEndian.PutUint16(h[34:], uint16(bits))
	copy(h[36:], "data")
	return h
}

func TestStreamFormatAcceptsSnapcastPCM(t *testing.T) {
	for _, bits := range []int{16, 32} {
		h := snapcastWAVHeader(44100, bits, 2)
		got, header, err := streamFormat(append(sized([]byte("pcm")), sized(h)...))
		if err != nil || got != (format{44100, bits, 2, true}) || !bytes.Equal(header, h) {
			t.Fatalf("%d-bit PCM: got %v %v", bits, got, err)
		}
	}
}

func TestStreamFormatRejectsAmbiguousOrBrokenPCM(t *testing.T) {
	// Snapcast's 24-bit PCM uses four-byte samples while the WAV header says 24 bits.
	_, _, err := streamFormat(append(sized([]byte("pcm")), sized(snapcastWAVHeader(44100, 24, 2))...))
	if err == nil || !strings.Contains(err.Error(), "44100:32:2") {
		t.Fatal("24-bit PCM should be refused with the 32-bit hint", err)
	}
	broken := snapcastWAVHeader(44100, 32, 2)
	binary.LittleEndian.PutUint16(broken[20:], 3) // IEEE float
	if _, _, err := streamFormat(append(sized([]byte("pcm")), sized(broken)...)); err == nil {
		t.Fatal("non-integer PCM should be refused")
	}
	if _, _, err := streamFormat(append(sized([]byte("pcm")), sized(broken[:20])...)); err == nil {
		t.Fatal("a short WAV header should be refused")
	}
	if _, _, err := streamFormat(append(sized([]byte("opus")), sized([]byte("x"))...)); err == nil {
		t.Fatal("other codecs stay unsupported")
	}
}

func TestPCMFormatLabel(t *testing.T) {
	if s := (format{44100, 32, 2, true}).String(); s != "PCM  44100 Hz  32 bit" {
		t.Fatal(s)
	}
}

func TestRawPCMSkipsTheContainerHeader(t *testing.T) {
	h := snapcastWAVHeader(44100, 32, 2)
	if decoderPreamble(format{44100, 32, 2, true}, h) != nil {
		t.Fatal("raw PCM input must not feed the WAV header to the decoder")
	}
	flac := []byte("fLaC....")
	if !bytes.Equal(decoderPreamble(format{44100, 24, 2, false}, flac), flac) {
		t.Fatal("FLAC still needs its stream header")
	}
}

func TestRawPCMDecoderArguments(t *testing.T) {
	route, _ := parseAudioRoute(nil)
	decoder, player := audioCommands(context.Background(), route, format{44100, 32, 2, true})
	args := strings.Join(decoder.Args, " ")
	if !strings.Contains(args, "-probesize 32 -analyzeduration 0") {
		t.Fatal("raw input must not be buffered for stream analysis before output starts", args)
	}
	if !strings.Contains(args, "-f s32le -ar 44100 -ac 2 -probesize 32 -analyzeduration 0 -i pipe:0") || strings.Contains(args, "-f flac") ||
		!strings.Contains(args, "-c:a pcm_s24le -f s24le") {
		t.Fatal("32-bit PCM should be read raw and written as 24-bit", args)
	}
	if !strings.Contains(strings.Join(player.Args, " "), "-f S24_3LE") {
		t.Fatal("wired output should stay packed 24-bit", player.Args)
	}
}

// 24-bit music inside 32-bit samples must reach ALSA bit for bit, and Bluetooth
// must still get the firmware sink's 44.1 kHz S16 contract.
func TestRawPCMDecodesExactly(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is needed for the PCM integration check")
	}
	var in32, want24, want16 bytes.Buffer
	for i := 0; i < 2048; i++ {
		for _, sample := range []int16{int16(i*53 - 27000), int16(27000 - i*37)} {
			v24 := int32(sample)<<8 + int32(i%128)
			binary.Write(&in32, binary.LittleEndian, v24<<8)
			u := uint32(v24)
			want24.Write([]byte{byte(u), byte(u >> 8), byte(u >> 16)})
			binary.Write(&want16, binary.LittleEndian, sample)
		}
	}
	for _, test := range []struct {
		name, route string
		want        []byte
	}{
		{"wired", "", want24.Bytes()},
		{"bluetooth", "plug:bluealsa 30", want16.Bytes()},
	} {
		t.Run(test.name, func(t *testing.T) {
			route, _ := parseAudioRoute([]byte(test.route))
			decoder, _ := audioCommands(context.Background(), route, format{44100, 32, 2, true})
			decoder.Path, decoder.Args[0] = ffmpeg, ffmpeg
			decoder.Stdin = bytes.NewReader(in32.Bytes())
			got, err := decoder.Output()
			if err != nil || !bytes.Equal(got, test.want) {
				t.Fatalf("PCM mismatch: got %d bytes, wanted %d, error %v", len(got), len(test.want), err)
			}
		})
	}
}

func TestRelayRefusesRawPCM(t *testing.T) {
	w := httptest.NewRecorder()
	if err := relayStart(w, format{44100, 32, 2, true}); err == nil {
		t.Fatal("the firmware URL player expects FLAC; raw PCM needs the Spotify adapter")
	}
}
