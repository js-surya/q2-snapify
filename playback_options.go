package main

func (s settings) activeServer() string {
	if s.Stream16 && s.Server16 != "" {
		return s.Server16
	}
	if s.Server != "" {
		return s.Server
	}
	// Encore forwards Snapcast's /stream WebSocket on its own port, so one
	// address carries both control and audio.
	return encoreStreamAddress(s.EncoreURL)
}

type playbackOptions struct {
	BufferMS     int `json:"buffer_ms,omitempty"`
	OutputBits   int `json:"output_bits,omitempty"`
	TrimDB       int `json:"trim_db,omitempty"`
	SyncOffsetMS int `json:"sync_offset_ms,omitempty"`
	// SpotifyVolume lets Spotify's own volume scale the samples. Off by default:
	// Snapify holds it at 100 so only the Q2's volume changes.
	SpotifyVolume bool `json:"spotify_volume,omitempty"`
}

func (p playbackOptions) normalized() playbackOptions {
	if p.BufferMS != 150 && p.BufferMS != 350 && p.BufferMS != 800 {
		p.BufferMS = 350
	}
	if p.OutputBits != 16 {
		p.OutputBits = 0 // preserve the source rather than inventing extra bits
	}
	if p.TrimDB < -6 || p.TrimDB > 0 {
		p.TrimDB = 0
	}
	p.SyncOffsetMS = max(-1000, min(p.SyncOffsetMS, 3000))
	return p
}

func pcmFormat(route audioRoute, source format) format {
	if route.firmwareSink {
		return format{44100, 16, 2, false}
	}
	if route.options.OutputBits == 16 {
		source.bits = 16
	}
	if source.bits == 32 {
		// Q2's DAC takes 24 bits; 24-bit music arrives with an empty low byte.
		source.bits = 24
	}
	source.raw = false
	return source
}
