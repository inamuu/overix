package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunInitCreatesScaffold(t *testing.T) {
	root := t.TempDir()
	restoreDir := chdir(t, root)
	defer restoreDir()

	restoreWriters, out, errOut := captureWriters()
	defer restoreWriters()

	if code := run([]string{"init"}); code != 0 {
		t.Fatalf("run(init) = %d, want 0; stderr=%s", code, errOut.String())
	}

	for _, path := range []string{
		"inventory.yml",
		filepath.Join("group", "web.yml"),
		filepath.Join("tasks", "common.yml"),
	} {
		if _, err := os.Stat(filepath.Join(root, path)); err != nil {
			t.Fatalf("expected %s to exist: %v", path, err)
		}
	}

	if !strings.Contains(out.String(), "next: overix apply -f group/web.yml --dry-run") {
		t.Fatalf("stdout does not contain next step:\n%s", out.String())
	}
}

func captureWriters() (func(), *bytes.Buffer, *bytes.Buffer) {
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	prevStdout := stdout
	prevStderr := stderr
	stdout = out
	stderr = errOut
	return func() {
		stdout = prevStdout
		stderr = prevStderr
	}, out, errOut
}

func chdir(t *testing.T, dir string) func() {
	t.Helper()

	prev, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd() error = %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir(%s) error = %v", dir, err)
	}
	return func() {
		if err := os.Chdir(prev); err != nil {
			t.Fatalf("restore Chdir(%s) error = %v", prev, err)
		}
	}
}
