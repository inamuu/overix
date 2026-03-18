package scaffold

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInitCreatesMinimalProject(t *testing.T) {
	root := t.TempDir()

	result, err := Init(root)
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	wantCreated := []string{
		"group/",
		"tasks/",
		"inventory.yml",
		"group/web.yml",
		"tasks/common.yml",
	}
	if !reflect.DeepEqual(result.Created, wantCreated) {
		t.Fatalf("Created = %#v, want %#v", result.Created, wantCreated)
	}

	assertFileContains(t, filepath.Join(root, "inventory.yml"), "hosts:")
	assertFileContains(t, filepath.Join(root, "inventory.yml"), "web1:")
	assertFileContains(t, filepath.Join(root, "group", "web.yml"), "target: web")
	assertFileContains(t, filepath.Join(root, "tasks", "common.yml"), "cmd: hostname")
}

func TestInitKeepsExistingFiles(t *testing.T) {
	root := t.TempDir()
	original := "hosts:\n  existing:\n    group: web\n    connection: ssh\n"
	mustWrite(t, filepath.Join(root, "inventory.yml"), original)

	result, err := Init(root)
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(root, "inventory.yml"))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if string(data) != original {
		t.Fatalf("inventory.yml was overwritten:\n%s", data)
	}

	if !reflect.DeepEqual(result.Skipped, []string{"inventory.yml"}) {
		t.Fatalf("Skipped = %#v, want %#v", result.Skipped, []string{"inventory.yml"})
	}
}

func assertFileContains(t *testing.T, path, want string) {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", path, err)
	}
	if !strings.Contains(string(data), want) {
		t.Fatalf("%s does not contain %q:\n%s", path, want, data)
	}
}

func mustWrite(t *testing.T, path, contents string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s) error = %v", path, err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("WriteFile(%s) error = %v", path, err)
	}
}
