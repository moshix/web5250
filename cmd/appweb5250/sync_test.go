// Copyright 2026 by moshix. All rights reserved.

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// sharedFiles are copied from cmd/web5250 by build_web5250.bash
// (copy_shared_sources). Always edit the cmd/web5250 original and rerun the
// script; this test fails when a copy drifts, so the app binary can never
// silently ship an older bridge or UI than the standalone server.
var sharedFiles = []string{
	"bridge.go",
	"version.go",
	"static/web5250/index.html",
	"static/web5250/terminal.js",
	"static/web5250/style.css",
	"static/web5250/favicon.svg",
}

func TestSharedCopiesAreInSync(t *testing.T) {
	for _, f := range sharedFiles {
		want, err := os.ReadFile(filepath.Join("..", "web5250", f))
		if err != nil {
			t.Errorf("reading original %s: %v", f, err)
			continue
		}
		got, err := os.ReadFile(f)
		if err != nil {
			t.Errorf("reading copy %s: %v (run ./build_web5250.bash)", f, err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from cmd/web5250/%s; run ./build_web5250.bash",
				f, f)
		}
	}
}

// Every file under cmd/web5250/static must be in sharedFiles, or a new
// asset would be missing from the app's embedded UI.
func TestSharedFilesListComplete(t *testing.T) {
	listed := map[string]bool{}
	for _, f := range sharedFiles {
		listed[f] = true
	}
	root := filepath.Join("..", "web5250")
	filepath.Walk(filepath.Join(root, "static"),
		func(p string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			if !listed[filepath.ToSlash(rel)] {
				t.Errorf("%s is not copied into cmd/appweb5250", rel)
			}
			return nil
		})
}
