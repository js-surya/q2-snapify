package main

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

func trackURI(track string) string {
	if strings.HasPrefix(track, "spotify:") || track == "" {
		return track
	}
	return "spotify:track:" + track
}

// The unchanged catalog helper already knows Spotify's context/offset protocol.
// Prepare that context without an audible sink, then ask official Soloist to
// become active through its documented Connect command. Verify the resulting
// context instead of sending a made-up offset field to Soloist's play API.
func (e *encoreClient) playContext(ctx context.Context, args []string) q2spot.Reply {
	if len(args) < 3 || !spotifyURI(args[0]) || !digits(args[1]) || !spotifyURI(args[2]) {
		return failure("Invalid playlist selection")
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// Starting at the first item needs no offset extension. Let Soloist load
	// its own context directly, preserving its native queue and repeat rules.
	e.mu.Lock()
	shuffle := e.shuffle
	e.mu.Unlock()
	if args[1] == "0" && !shuffle {
		if err := e.command(ctx, "play", map[string]any{"uri": args[0]}); err != nil {
			return failure(err.Error())
		}
		until := time.Now().Add(2 * time.Second)
		for time.Now().Before(until) && ctx.Err() == nil {
			e.mu.Lock()
			matched := e.contextURI == args[0] && e.item.URI == args[2] && e.playing
			e.mu.Unlock()
			if matched {
				return reply()
			}
			select {
			case <-ctx.Done():
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	before, _ := os.ReadFile(catalogStatePath)
	previous := catalogView(before, monotonicMS()).Track
	r, err := appRequestAt(ctx, catalogSocket, "play", args...)
	if err != nil || r.Status != "ok" {
		return failure("Could not prepare the playlist context. Try again.")
	}
	prepared := false
	expected := args[2]
	until := time.Now().Add(4 * time.Second)
	for time.Now().Before(until) && ctx.Err() == nil {
		raw, _ := os.ReadFile(catalogStatePath)
		if v := catalogView(raw, monotonicMS()); v.Playing && v.Track != "" && (trackURI(v.Track) == args[2] || v.Track != previous) {
			// Spotify may relink a selection to the playable regional edition.
			// load_checked already accepted this context/offset; retain that edition.
			expected = trackURI(v.Track)
			prepared = true
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(50 * time.Millisecond):
		}
	}
	if prepared {
		if e.command(ctx, "activate", nil) == nil {
			_ = e.command(ctx, "get_state", nil)
			until = time.Now().Add(4 * time.Second)
			for time.Now().Before(until) && ctx.Err() == nil {
				e.mu.Lock()
				matched := (e.item.URI == expected || e.item.URI == args[2]) && e.contextURI == args[0] && e.playing
				e.mu.Unlock()
				if matched {
					return reply()
				}
				select {
				case <-ctx.Done():
				case <-time.After(50 * time.Millisecond):
				}
			}
		}
	}
	// Some Soloist versions may not import another Connect device's context.
	// Honour the selected track but explicitly report that limitation.
	if parent.Err() != nil {
		return failure("Playback selection was cancelled")
	}
	if err := e.command(parent, "play", map[string]any{"uri": args[2]}); err != nil {
		return failure(err.Error())
	}
	return q2spot.Reply{Status: "ok", Message: "Playing track; this Soloist did not retain the playlist context"}
}
