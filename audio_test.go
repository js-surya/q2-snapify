package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFirmwareOutputRoutes(t *testing.T) {
	for _, test := range []struct {
		name, text, device, volume string
		helper, invalid            bool
	}{
		{"wired", "", "plughw:0,0", "", false, false},
		{"bluetooth", "plug:bluealsa 30\n", "plug:bluealsa", "30", true, false},
		{"hardware volume", "usb h55\n", "usb", "h55", true, false},
		{"wired, as 2.0.2 writes it", "plughw:0,0 h40\n", "plughw:0,0", "h40", false, false},
		{"missing volume", "plug:bluealsa", "", "", false, true},
		{"bad volume", "plug:bluealsa loud", "", "", false, true},
		{"excessive volume", "plug:bluealsa 101", "", "", false, true},
		{"negative volume", "plug:bluealsa -1", "", "", false, true},
		{"extra fields", "plug:bluealsa 30 unexpected", "", "", false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, err := parseAudioRoute([]byte(test.text))
			if (err != nil) != test.invalid {
				t.Fatalf("route error: %v", err)
			}
			if !test.invalid && (r.device != test.device || r.volume != test.volume || r.firmwareSink != test.helper) {
				t.Fatalf("unexpected output: %+v", r)
			}
		})
	}
	path := filepath.Join(t.TempDir(), "output")
	r, err := readAudioRoute(path)
	if err != nil || r.device != "plughw:0,0" || r.firmwareSink {
		t.Fatal("absent output file should select the headphone DAC", r, err)
	}
	if err := os.WriteFile(path, []byte("plug:bluealsa 25\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err = readAudioRoute(path)
	if err != nil || r.device != "plug:bluealsa" || !r.firmwareSink {
		t.Fatal("firmware route update was not read", r, err)
	}
}

func TestOutputChangesKeepVolumeUpdatesInTheRunningSink(t *testing.T) {
	a, _ := parseAudioRoute([]byte("plug:bluealsa 25"))
	b, _ := parseAudioRoute([]byte("plug:bluealsa 40"))
	wired, _ := parseAudioRoute(nil)
	usb, _ := parseAudioRoute([]byte("usb 40"))
	hardware, _ := parseAudioRoute([]byte("usb h40"))
	if !a.sameDestination(b) {
		t.Fatal("a volume adjustment should not restart Bluetooth audio")
	}
	if a.sameDestination(wired) || a.sameDestination(usb) || usb.sameDestination(hardware) {
		t.Fatal("device or volume mode changes must reopen the output")
	}
}

func TestBluetoothSinkGetsItsRequiredPCMFormat(t *testing.T) {
	route, _ := parseAudioRoute([]byte("plug:bluealsa 30"))
	decoder, player := audioCommands(context.Background(), route, format{96000, 24, 2, false})
	if !reflect.DeepEqual(player.Args, []string{"/usr/bin/q2video", "-s", "plug:bluealsa", "30"}) {
		t.Fatal("Bluetooth should use the firmware sink and its volume", player.Args)
	}
	args := strings.Join(decoder.Args, " ")
	if !strings.Contains(args, "-ar 44100 -ac 2") || !strings.Contains(args, "-c:a pcm_s16le -f s16le") {
		t.Fatal("24-bit/high-rate input must be converted to the q2video stdin contract", args)
	}
}

func TestAudioDecoderPreservesWired24BitAndConvertsBluetooth(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is needed for the PCM integration check")
	}
	var pcm24, pcm16 bytes.Buffer
	for i := 0; i < 1024; i++ {
		for _, sample := range []int16{int16(i*53 - 27000), int16(27000 - i*37)} {
			// Exercise real lower 24-bit data while keeping the nearest S16
			// value unchanged for the Bluetooth conversion check.
			value := uint32((int32(sample) << 8) + int32(i%128))
			pcm24.Write([]byte{byte(value), byte(value >> 8), byte(value >> 16)})
			binary.Write(&pcm16, binary.LittleEndian, sample)
		}
	}
	encode := exec.Command(ffmpeg, "-v", "error", "-f", "s24le", "-ar", "44100", "-ac", "2", "-i", "pipe:0", "-c:a", "flac", "-f", "flac", "pipe:1")
	encode.Stdin = bytes.NewReader(pcm24.Bytes())
	flac, err := encode.Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, route string
		want        []byte
	}{
		{"wired", "", pcm24.Bytes()},
		{"bluetooth", "plug:bluealsa 30", pcm16.Bytes()},
	} {
		t.Run(test.name, func(t *testing.T) {
			route, _ := parseAudioRoute([]byte(test.route))
			decoder, _ := audioCommands(context.Background(), route, format{44100, 24, 2, false})
			decoder.Path, decoder.Args[0] = ffmpeg, ffmpeg
			decoder.Stdin = bytes.NewReader(flac)
			got, err := decoder.Output()
			if err != nil || !bytes.Equal(got, test.want) {
				t.Fatalf("PCM mismatch: got %d bytes, wanted %d, error %v", len(got), len(test.want), err)
			}
		})
	}
}
