package main

import (
	"testing"
	"time"
)

func TestNetworkProblemsWaitOutTheStartupGrace(t *testing.T) {
	start := time.Unix(1000, 0)
	e := &encoreClient{graceUntil: start.Add(encoreStartupGrace)}
	e.setConnectionProblem("Cannot resolve the Encore host. Check its address and Tailscale DNS.")
	if got := e.statusAt(start.Add(10 * time.Second)); got != "Connecting to Encore" {
		t.Fatalf("during the grace: %q", got)
	}
	if got := e.statusAt(start.Add(encoreStartupGrace + time.Second)); got != "Cannot resolve the Encore host. Check its address and Tailscale DNS." {
		t.Fatalf("after the grace: %q", got)
	}
}

func TestSetupProblemsShowDuringTheStartupGrace(t *testing.T) {
	start := time.Unix(1000, 0)
	e := &encoreClient{graceUntil: start.Add(encoreStartupGrace)}
	e.setConnectionProblem("Encore rejected the control token. Update it in Snapify → Settings.")
	if got := e.statusAt(start); got != "Encore rejected the control token. Update it in Snapify → Settings." {
		t.Fatalf("got %q", got)
	}
}

func TestSettingsVersionRowNamesTheBuild(t *testing.T) {
	old := version
	version = "q2-v9.9"
	defer func() { version = old }()
	row := versionRow()
	if row.Kind != "info" || row.Title != "Version" || row.Subtitle != "q2-v9.9" {
		t.Fatalf("got %+v", row)
	}
}
