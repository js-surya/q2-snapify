package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
)

type output struct {
	input  io.WriteCloser
	cancel context.CancelFunc
	done   chan struct{}
}

func (o *output) Write(b []byte) (int, error) { return o.input.Write(b) }

func (o *output) Close() error {
	o.cancel()
	o.input.Close()
	<-o.done
	return nil
}

func openAudio(parent context.Context, device string, f format, header []byte) (io.WriteCloser, error) {
	ctx, cancel := context.WithCancel(parent)
	typeName := fmt.Sprintf("s%dle", f.bits)
	alsaFormat := "S16_LE"
	if f.bits == 24 {
		alsaFormat = "S24_3LE"
	}
	player := exec.CommandContext(ctx, "/usr/bin/aplay", "-q", "-D", device, "-t", "raw",
		"-c", strconv.Itoa(f.channels), "-r", strconv.Itoa(f.rate), "-f", alsaFormat)
	decoder := exec.CommandContext(ctx, "/usr/bin/ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
		"-f", "flac", "-probesize", "32", "-analyzeduration", "0", "-i", "pipe:0", "-map", "0:a:0",
		"-c:a", "pcm_"+typeName, "-f", typeName, "-flush_packets", "1", "pipe:1")
	pcmRead, pcmWrite, err := os.Pipe()
	if err != nil {
		cancel()
		return nil, err
	}
	defer pcmRead.Close()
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
		close(done)
	}()
	o := &output{input, cancel, done}
	if _, err := o.Write(header); err != nil {
		o.Close()
		return nil, err
	}
	return o, nil
}
