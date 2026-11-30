package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

func verifySpotifyBackup(directory string) error {
	b, err := os.ReadFile(filepath.Join(directory, "manifest.sha256"))
	if err != nil {
		return errors.New("Backup manifest is missing; run the current card installer first")
	}
	expected := map[string]string{}
	for line := range strings.SplitSeq(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && len(f[0]) == 64 {
			expected[strings.TrimPrefix(f[1], "*")] = f[0]
		}
	}
	for _, name := range []string{"librespot", "run", "aplay.sh"} {
		file, err := os.Open(filepath.Join(directory, name))
		if err != nil {
			return errors.New("Original Spotify backup is incomplete")
		}
		h := sha256.New()
		_, err = io.Copy(h, file)
		file.Close()
		if err != nil || expected[name] != hex.EncodeToString(h.Sum(nil)) {
			return errors.New("Original Spotify backup checksum failed")
		}
	}
	return nil
}

func reapplyAdapter(ctx context.Context, root string) error {
	if err := verifySpotifyBackup(filepath.Join(root, ".snapify", "spotify-backup")); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", filepath.Join(root, ".snapify", "install.sh"), root, "--reapply")
	if err := cmd.Run(); err != nil {
		return errors.New("Could not re-apply the adapter; check the card installation and backup")
	}
	return nil
}

type diagnosticReport struct {
	Time        string        `json:"time"`
	Backend     string        `json:"backend"`
	Encore      string        `json:"encore"`
	VaultToken  bool          `json:"vault_token_available"`
	BackupValid bool          `json:"backup_valid"`
	AudioProbe  string        `json:"audio_probe"`
	Output      string        `json:"output"`
	Playback    *streamReport `json:"recent_playback,omitempty"`
}

func diagnose(ctx context.Context, s settings, encore *encoreClient) q2spot.Reply {
	d := diagnosticReport{Time: time.Now().UTC().Format(time.RFC3339), Backend: backendName(), Encore: encore.status(), AudioProbe: "Not configured"}
	_, err := encoreToken()
	d.VaultToken = err == nil
	d.BackupValid = verifySpotifyBackup("/mnt/mmc/.snapify/spotify-backup") == nil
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
