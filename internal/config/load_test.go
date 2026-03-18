package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadPlan(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "inventory.yml"), `
hosts:
  web2:
    group: web
    connection: ssh
  web1:
    group: web
    connection: ssh
  db1:
    group: db
    connection: ssh
`)
	mustWrite(t, filepath.Join(root, "group", "web.yml"), `
target: web
include:
  - tasks/common.yml
vars:
  app_user: ec2-user
`)
	mustWrite(t, filepath.Join(root, "tasks", "common.yml"), `
tasks:
  - name: create file
    file:
      path: /tmp/test.txt
      content: hello {{ .app_user }}
      mode: "0644"
`)

	plan, err := LoadPlan(filepath.Join(root, "group", "web.yml"))
	if err != nil {
		t.Fatalf("LoadPlan() error = %v", err)
	}
	if got, want := plan.RootDir, root; got != want {
		t.Fatalf("RootDir = %q, want %q", got, want)
	}
	if len(plan.Hosts) != 2 {
		t.Fatalf("len(plan.Hosts) = %d, want 2", len(plan.Hosts))
	}
	if plan.Hosts[0].Name != "web1" || plan.Hosts[1].Name != "web2" {
		t.Fatalf("hosts not sorted: %#v", plan.Hosts)
	}
	if len(plan.Tasks) != 1 {
		t.Fatalf("len(plan.Tasks) = %d, want 1", len(plan.Tasks))
	}
	if plan.Tasks[0].Kind() != "file" {
		t.Fatalf("task kind = %q, want file", plan.Tasks[0].Kind())
	}
	if got, want := plan.Tasks[0].BaseDir, filepath.Join(root, "tasks"); got != want {
		t.Fatalf("BaseDir = %q, want %q", got, want)
	}
}

func TestSelectHosts(t *testing.T) {
	plan := Plan{
		Hosts: []Host{
			{Name: "web1", Group: "web"},
			{Name: "web2", Group: "web"},
		},
	}

	targeted, err := plan.SelectHosts("web2")
	if err != nil {
		t.Fatalf("SelectHosts() error = %v", err)
	}
	if len(targeted) != 1 || targeted[0].Name != "web2" {
		t.Fatalf("SelectHosts(web2) = %#v", targeted)
	}

	all, err := plan.SelectHosts("web")
	if err != nil {
		t.Fatalf("SelectHosts(web) error = %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("SelectHosts(web) len = %d, want 2", len(all))
	}
}

func TestTaskValidateRequiresSingleModule(t *testing.T) {
	task := Task{
		Name: "invalid",
		File: &FileTask{Path: "/tmp/a"},
		Copy: &CopyTask{Src: "a", Dest: "b"},
	}
	if err := task.Validate(); err == nil {
		t.Fatal("Validate() expected error, got nil")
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
