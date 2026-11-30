package main

func (s settings) activeServer() string {
	if s.Stream16 && s.Server16 != "" {
		return s.Server16
	}
	return s.Server
}

type playbackOptions struct {
	BufferMS     int `json:"buffer_ms,omitempty"`
	OutputBits   int `json:"output_bits,omitempty"`
	TrimDB       int `json:"trim_db,omitempty"`
	SyncOffsetMS int `json:"sync_offset_ms,omitempty"`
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
		return format{44100, 16, 2}
	}
	if route.options.OutputBits == 16 {
		source.bits = 16
	}
	return source
}
