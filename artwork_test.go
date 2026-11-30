package main

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestCoverKeepsOriginalAspectRatio(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 160, 80))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{190, 20, 100, 255}), image.Point{}, draw.Src)
	thumb := fitCover(src, 64)
	if thumb.RGBAAt(0, 0) == src.RGBAAt(0, 0) || thumb.RGBAAt(32, 32) != src.RGBAAt(0, 0) {
		t.Fatal("cover was cropped or stretched")
	}
	i := spotifyItem{Images: []spotifyImage{{URL: "https://i.scdn.co/image/small", Width: 64}, {URL: "https://i.scdn.co/image/large", Width: 300}}}
	if i.cover(64) != i.Images[0].URL || i.cover(192) != i.Images[1].URL {
		t.Fatal("wrong image resolution selected")
	}
}
