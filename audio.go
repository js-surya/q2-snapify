package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type output struct {
	input  io.WriteCloser
	cancel context.CancelFunc
	done   chan struct{}
	pcm    *os.File
	format format
	route  audioRoute
}

func (o *output) Write(b []byte) (int, error) { return o.input.Write(b) }

func (o *output) Close() error {
	o.cancel()
	o.input.Close()
	<-o.done
	return nil
}

func (o *output) Latency() time.Duration {
	frames := queuedPCMBytes(o.pcm) / (o.format.channels * o.format.bits / 8)
	delay := time.Duration(frames) * time.Second / time.Duration(o.format.rate)
	if o.route.firmwareSink {
		return delay + 200*time.Millisecond // q2video's configured ALSA latency
	}
	if b, err := os.ReadFile("/proc/asound/card0/pcm0p/sub0/status"); err == nil {
		for line := range strings.SplitSeq(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) >= 2 && f[0] == "delay" {
				n, _ := strconv.Atoi(f[len(f)-1])
				delay += time.Duration(max(0, n)) * time.Second / time.Duration(o.format.rate)
			}
		}
	}
	return delay
}

func audioCommands(ctx context.Context, route audioRoute, f format) (*exec.Cmd, *exec.Cmd) {
	pcm := pcmFormat(route, f)
	typeName := fmt.Sprintf("s%dle", pcm.bits)
	alsaFormat := "S16_LE"
	if pcm.bits == 24 {
		alsaFormat = "S24_3LE"
	}
	player := exec.CommandContext(ctx, "/usr/bin/aplay", "-q", "-D", route.device, "-t", "raw",
		"-c", strconv.Itoa(f.channels), "-r", strconv.Itoa(f.rate), "-f", alsaFormat)
	if route.options.BufferMS > 0 {
		player.Args = append(player.Args, "--buffer-time", strconv.Itoa(route.options.BufferMS*1000))
	}
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	if f.raw {
		// Snapcast codec=pcm: the WAV header is not passed on, so name the layout.
		args = append(args, "-f", fmt.Sprintf("s%dle", f.bits), "-ar", strconv.Itoa(f.rate), "-ac", strconv.Itoa(f.channels))
	} else {
		args = append(args, "-f", "flac")
	}
	// Live input: start output at once instead of buffering seconds for analysis.
	args = append(args, "-probesize", "32", "-analyzeduration", "0", "-i", "pipe:0", "-map", "0:a:0")
	if route.firmwareSink {
		// q2video -s reads 44.1 kHz S16 stereo, regardless of the FLAC format.
		// It also follows firmware volume, Mono Audio and channel-swap controls.
		typeName = "s16le"
		args = append(args, "-ar", "44100", "-ac", "2")
		player = exec.CommandContext(ctx, "/usr/bin/q2video", "-s", route.device, route.volume)
	}
	if route.options.TrimDB < 0 {
		args = append(args, "-af", fmt.Sprintf("volume=%ddB", route.options.TrimDB))
	}
	args = append(args, "-c:a", "pcm_"+typeName, "-f", typeName, "-flush_packets", "1", "pipe:1")
	return exec.CommandContext(ctx, "/usr/bin/ffmpeg", args...), player
}

func openAudio(parent context.Context, route audioRoute, f format, header []byte) (io.WriteCloser, error) {
	ctx, cancel := context.WithCancel(parent)
	decoder, player := audioCommands(ctx, route, f)
	audioProcessOptions(decoder)
	audioProcessOptions(player)
	pcmRead, pcmWrite, err := os.Pipe()
	if err != nil {
		cancel()
		return nil, err
	}
	keepPCM := false
	defer func() {
		if !keepPCM {
			pcmRead.Close()
		}
	}()
	defer pcmWrite.Close()
	decoder.Stdout = pcmWrite
	player.Stdin = pcmRead
	decoder.Stderr, player.Stderr = os.Stderr, os.Stderr

	input, err := decoder.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err = player.Start(); err != nil {
		cancel()
		input.Close()
		return nil, err
	}
	if err = decoder.Start(); err != nil {
		cancel()
		input.Close()
		player.Wait()
		return nil, err
	}
	done := make(chan struct{})
	keepPCM = true
	go func() {
		exits := make(chan error, 2)
		go func() { exits <- decoder.Wait() }()
		go func() { exits <- player.Wait() }()
		err := <-exits
		if ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "audio process exited:", err)
		}
		cancel()
		<-exits
		pcmRead.Close()
		close(done)
	}()
	o := &output{input: input, cancel: cancel, done: done, pcm: pcmRead, format: pcmFormat(route, f), route: route}
	if _, err := o.Write(decoderPreamble(f, header)); err != nil {
		o.Close()
		return nil, err
	}
	return o, nil
}

// decoderPreamble is what the decoder reads before the first audio chunk:
// FLAC needs its stream header; raw PCM is described by arguments instead.
func decoderPreamble(f format, header []byte) []byte {
	if f.raw {
		return nil
	}
	return header
}
