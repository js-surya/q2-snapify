package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type lyricLine struct {
	ms   int
	text string
}

var lyricStamp = regexp.MustCompile(`^\[([0-9]{1,3}):([0-5][0-9])(?:\.([0-9]{1,3}))?\]`)

func parseLyrics(raw string) []lyricLine {
	var lines []lyricLine
	for row := range strings.SplitSeq(strings.TrimPrefix(raw, "\ufeff"), "\n") {
		row = strings.TrimSpace(row)
		var stamps []int
		for {
			m := lyricStamp.FindStringSubmatch(row)
			if m == nil {
				break
			}
			minutes, _ := strconv.Atoi(m[1])
			seconds, _ := strconv.Atoi(m[2])
			fraction, _ := strconv.Atoi(m[3] + strings.Repeat("0", 3-len(m[3])))
			stamps = append(stamps, (minutes*60+seconds)*1000+fraction)
			row = strings.TrimSpace(row[len(m[0]):])
		}
		for _, stamp := range stamps {
			lines = append(lines, lyricLine{stamp, row})
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].ms < lines[j].ms })
	return lines
}

type lyricRecord struct {
	SyncedLyrics string
	Duration     float64
}

func fetchLyrics(ctx context.Context, client *http.Client, track spotifyItem) ([]lyricLine, error) {
	request := func(operation string, q url.Values, target any) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://lrclib.net/api/"+operation+"?"+q.Encode(), nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "Snapify (Q2 Pod card app)")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return nil
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("lyrics request failed (%d)", resp.StatusCode)
		}
		return json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(target)
	}

	if track.Name == "" || len(track.Artists) == 0 {
		return nil, errors.New("missing track details")
	}
	artist := track.Artists[0].Name
	duration := (track.Duration + 500) / 1000
	q := url.Values{"track_name": {track.Name}, "artist_name": {artist}}
	exact := url.Values{"track_name": {track.Name}, "artist_name": {artist}, "album_name": {track.Album.Name}, "duration": {strconv.Itoa(duration)}}
	var record lyricRecord
	if err := request("get", exact, &record); err != nil {
		return nil, err
	}
	if lines := parseLyrics(record.SyncedLyrics); len(lines) > 0 {
		return lines, nil
	}
	var matches []lyricRecord
	if err := request("search", q, &matches); err != nil {
		return nil, err
	}
	for _, match := range matches {
		if duration > 0 && (match.Duration < float64(duration-4) || match.Duration > float64(duration+4)) {
			continue
		}
		if lines := parseLyrics(match.SyncedLyrics); len(lines) > 0 {
			return lines, nil
		}
	}
	return nil, nil
}

func (c *spotifyClient) lyricLines(ctx context.Context, track spotifyItem) ([]lyricLine, error) {
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	c.lyricsMu.Lock()
	defer c.lyricsMu.Unlock()
	if c.lyricTrack != track.URI {
		lines, err := fetchLyrics(ctx, c.http, track)
		if err != nil {
			return nil, errors.New("Lyrics unavailable")
		}
		c.lyricTrack, c.lyrics = track.URI, lines
	}
	return c.lyrics, nil
}
