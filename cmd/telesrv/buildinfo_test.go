package main

import "testing"

func TestReleaseVersion(t *testing.T) {
	if version != "1.0.2" {
		t.Fatalf("version = %q, want 1.0.2", version)
	}
	if got := currentBuildMetadata().Version; got != version {
		t.Fatalf("metadata version = %q, want %q", got, version)
	}
}
