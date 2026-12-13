package main

import "github.com/js-surya/q2-snapify/internal/q2spot"

// version is the release tag, set by build.sh with -ldflags "-X main.version=…".
var version = "dev"

func versionRow() q2spot.Row { return info("Version", version) }
