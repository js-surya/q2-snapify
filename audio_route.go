package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const nativeOutputPath = "/tmp/q2-librespot.out"

// The firmware leaves this file absent for the normal headphone DAC. Other
// outputs carry a device and volume for its existing q2video -s sink.
type audioRoute struct {
	device, volume string
	firmwareSink   bool
	options        playbackOptions
}

func parseAudioRoute(b []byte) (audioRoute, error) {
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return audioRoute{device: "plughw:0,0"}, nil
	}
	if len(f) != 2 {
		return audioRoute{}, errors.New("invalid firmware audio output")
	}
	v := strings.TrimPrefix(f[1], "h")
	volume, err := strconv.Atoi(v)
	if err != nil || volume < 0 || volume > 100 {
		return audioRoute{}, errors.New("invalid firmware output volume")
	}
	return audioRoute{device: f[0], volume: f[1], firmwareSink: true}, nil
}

func readAudioRoute(path string) (audioRoute, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return parseAudioRoute(nil)
	}
	if err != nil {
		return audioRoute{}, fmt.Errorf("read firmware audio output: %w", err)
	}
	return parseAudioRoute(b)
}

func (r audioRoute) sameDestination(other audioRoute) bool {
	// q2video receives volume changes directly from the firmware's sink socket.
	// A change between software/hardware volume still needs a fresh sink.
	return r.device == other.device && r.firmwareSink == other.firmwareSink &&
		strings.HasPrefix(r.volume, "h") == strings.HasPrefix(other.volume, "h") &&
		r.options.BufferMS == other.options.BufferMS && r.options.OutputBits == other.options.OutputBits && r.options.TrimDB == other.options.TrimDB
}
