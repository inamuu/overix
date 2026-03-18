package scaffold

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type Result struct {
	RootDir string
	Created []string
	Skipped []string
}

var directories = []string{
	"group",
	"tasks",
}

var files = []struct {
	Path     string
	Contents string
}{
	{
		Path: "inventory.yml",
		Contents: `hosts:
  web1:
    group: web
    connection: ssh
`,
	},
	{
		Path: "group/web.yml",
		Contents: `target: web

include:
  - tasks/common.yml
`,
	},
	{
		Path: "tasks/common.yml",
		Contents: `tasks:
  - name: show hostname
    command:
      cmd: hostname
`,
	},
}

func Init(root string) (Result, error) {
	rootDir, err := filepath.Abs(root)
	if err != nil {
		return Result{}, fmt.Errorf("resolve root dir: %w", err)
	}

	result := Result{RootDir: rootDir}

	for _, dir := range directories {
		path := filepath.Join(rootDir, dir)
		info, err := os.Stat(path)
		switch {
		case err == nil:
			if !info.IsDir() {
				return Result{}, fmt.Errorf("%s already exists and is not a directory", path)
			}
		case errors.Is(err, os.ErrNotExist):
			if err := os.MkdirAll(path, 0o755); err != nil {
				return Result{}, fmt.Errorf("create directory %s: %w", path, err)
			}
			result.Created = append(result.Created, dir+"/")
		default:
			return Result{}, fmt.Errorf("stat directory %s: %w", path, err)
		}
	}

	for _, file := range files {
		path := filepath.Join(rootDir, file.Path)
		info, err := os.Stat(path)
		switch {
		case err == nil:
			if info.IsDir() {
				return Result{}, fmt.Errorf("%s already exists and is a directory", path)
			}
			result.Skipped = append(result.Skipped, file.Path)
		case errors.Is(err, os.ErrNotExist):
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return Result{}, fmt.Errorf("create parent directory for %s: %w", path, err)
			}
			if err := os.WriteFile(path, []byte(file.Contents), 0o644); err != nil {
				return Result{}, fmt.Errorf("write file %s: %w", path, err)
			}
			result.Created = append(result.Created, file.Path)
		default:
			return Result{}, fmt.Errorf("stat file %s: %w", path, err)
		}
	}

	return result, nil
}
