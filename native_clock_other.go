//go:build !linux

package main

import "time"

var nativeClockStart = time.Now()

func monotonicMS() int64 { return time.Since(nativeClockStart).Milliseconds() }
