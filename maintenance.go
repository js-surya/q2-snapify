package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

type diagnosticReport struct {
	Time       string        `json:"time"`
	Backend    string        `json:"backend"`
	Encore     string        `json:"encore"`
	VaultToken bool          `json:"vault_token_available"`
	SpotifyApp bool          `json:"spotify_app_signed_in"`
	AudioProbe string        `json:"audio_probe"`
	Output     string        `json:"output"`
	Playback   *streamReport `json:"recent_playback,omitempty"`
}

func diagnose(ctx context.Context, s settings, encore *encoreClient) q2spot.Reply {
	d := diagnosticReport{Time: time.Now().UTC().Format(time.RFC3339), Backend: backendName(), Encore: encore.status(), AudioProbe: "Not configured"}
	_, err := encoreToken()
	d.VaultToken = err == nil
	d.SpotifyApp = catalogInstalled()
	if s.activeServer() != "" {
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		err := (client{s.activeServer(), s.ID + "-diagnostic"}).stream(probeCtx, true, func(format string) { d.AudioProbe = format }, nil)
		if err != nil {
			d.AudioProbe = "Unreachable or unsupported stream"
		}
	}
	route, err := readAudioRoute(nativeOutputPath)
	switch {
	case err != nil:
		d.Output = "Unavailable"
	case strings.Contains(route.device, "bluealsa"):
		d.Output = "Bluetooth"
	case route.device == "usb":
		d.Output = "USB"
	case !route.firmwareSink:
		d.Output = "Headphones"
	default:
		d.Output = "Firmware-selected output"
	}
	if info, err := os.Stat("/tmp/q2-snapify.audio.json"); err == nil && time.Since(info.ModTime()) < 10*time.Second {
		var stats streamReport
		if raw, err := os.ReadFile("/tmp/q2-snapify.audio.json"); err == nil && json.Unmarshal(raw, &stats) == nil && stats.Chunks > 0 {
			d.Playback = &stats
		}
	}
	data, _ := json.MarshalIndent(d, "", "  ")
	if err := atomicWrite("/tmp/q2-snapify-diagnostics.json", append(data, '\n')); err != nil {
		return failure("Could not save diagnostic report")
	}
	return reply(info("Encore", d.Encore), info("Audio stream", d.AudioProbe), info("Output", d.Output), info("Report saved", "/tmp/q2-snapify-diagnostics.json"))
}
