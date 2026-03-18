package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/inamuu/overix/internal/config"
)

const remoteHelpers = `
run_root() {
	if [ "$(id -u)" -eq 0 ]; then
		"$@"
	elif command -v sudo >/dev/null 2>&1; then
		sudo "$@"
	else
		"$@"
	fi
}

mode_of() {
	if stat -c '%a' "$1" >/dev/null 2>&1; then
		stat -c '%a' "$1"
	else
		stat -f '%Lp' "$1"
	fi
}

hash_file() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | awk '{print $1}'
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | awk '{print $1}'
	else
		return 99
	fi
}
`

type Options struct {
	DryRun  bool
	Workers int
}

type Engine struct {
	out  io.Writer
	opts Options
}

type hostResult struct {
	Host  string
	Lines []string
	Err   error
}

type remoteStat struct {
	Exists bool
	IsDir  bool
	Mode   string
}

type commandFailure struct {
	Command  string
	ExitCode int
	Stderr   string
	Err      error
}

func (e *commandFailure) Error() string {
	if e.Stderr != "" {
		return fmt.Sprintf("%s failed with exit code %d: %s", e.Command, e.ExitCode, e.Stderr)
	}
	return fmt.Sprintf("%s failed with exit code %d", e.Command, e.ExitCode)
}

func (e *commandFailure) Unwrap() error {
	return e.Err
}

func New(out io.Writer, opts Options) *Engine {
	if opts.Workers <= 0 {
		opts.Workers = 5
	}
	return &Engine{out: out, opts: opts}
}

func (e *Engine) Apply(ctx context.Context, hosts []config.Host, tasks []config.Task, vars map[string]any) error {
	if len(hosts) == 0 {
		return errors.New("no hosts selected")
	}
	if len(tasks) == 0 {
		return errors.New("no tasks to run")
	}

	mode := "apply"
	if e.opts.DryRun {
		mode = "dry-run"
	}
	fmt.Fprintf(e.out, "%s %d task(s) across %d host(s)\n", mode, len(tasks), len(hosts))

	for i, task := range tasks {
		fmt.Fprintf(e.out, "==> [%d/%d] %s (%s)\n", i+1, len(tasks), task.Name, task.Kind())
		results, err := e.runTaskAcrossHosts(ctx, hosts, task, vars)
		for _, result := range results {
			if len(result.Lines) == 0 && result.Err == nil {
				fmt.Fprintf(e.out, "[%s] no changes\n", result.Host)
				continue
			}
			for _, line := range result.Lines {
				if strings.Contains(line, "\n") {
					for _, sub := range strings.Split(strings.TrimRight(line, "\n"), "\n") {
						fmt.Fprintf(e.out, "[%s] %s\n", result.Host, sub)
					}
					continue
				}
				fmt.Fprintf(e.out, "[%s] %s\n", result.Host, line)
			}
			if result.Err != nil {
				fmt.Fprintf(e.out, "[%s] ERROR: %v\n", result.Host, result.Err)
			}
		}
		if err != nil {
			return fmt.Errorf("task %q failed: %w", task.Name, err)
		}
	}

	return nil
}

func (e *Engine) runTaskAcrossHosts(ctx context.Context, hosts []config.Host, task config.Task, vars map[string]any) ([]hostResult, error) {
	workerCount := e.opts.Workers
	if workerCount > len(hosts) {
		workerCount = len(hosts)
	}

	jobs := make(chan config.Host)
	results := make(chan hostResult, len(hosts))

	var wg sync.WaitGroup
	for range workerCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for host := range jobs {
				lines, err := e.runTaskOnHost(ctx, host, task, vars)
				results <- hostResult{
					Host:  host.Name,
					Lines: lines,
					Err:   err,
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for _, host := range hosts {
			jobs <- host
		}
	}()

	wg.Wait()
	close(results)

	ordered := make([]hostResult, 0, len(hosts))
	errs := make([]error, 0)
	for result := range results {
		ordered = append(ordered, result)
		if result.Err != nil {
			errs = append(errs, result.Err)
		}
	}
	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].Host < ordered[j].Host
	})

	return ordered, errors.Join(errs...)
}

func (e *Engine) runTaskOnHost(ctx context.Context, host config.Host, task config.Task, vars map[string]any) ([]string, error) {
	connection := host.Connection
	if connection == "" {
		connection = "ssh"
	}
	if connection != "ssh" {
		return nil, fmt.Errorf("host %s uses unsupported connection %q", host.Name, connection)
	}

	switch task.Kind() {
	case "package":
		return e.runPackageTask(ctx, host, task, vars)
	case "file":
		return e.runInlineFileTask(ctx, host, task, vars)
	case "copy":
		return e.runCopyTask(ctx, host, task, vars)
	case "directory":
		return e.runDirectoryTask(ctx, host, task, vars)
	case "sync":
		return e.runSyncTask(ctx, host, task, vars)
	case "template":
		return e.runTemplateTask(ctx, host, task, vars)
	case "command":
		return e.runCommandTask(ctx, host, task, vars)
	case "service":
		return e.runServiceTask(ctx, host, task, vars)
	default:
		return nil, fmt.Errorf("task %q does not have a supported module", task.Name)
	}
}

func (e *Engine) runPackageTask(ctx context.Context, host config.Host, task config.Task, vars map[string]any) ([]string, error) {
	names := make([]string, 0, len(task.Package.Names))
	for _, name := range task.Package.Names {
		rendered, err := renderString(name, vars)
		if err != nil {
			return nil, err
		}
		names = append(names, rendered)
	}

	state := task.Package.State
	if state == "" {
		state = "present"
	}
	if state != "present" {
		return nil, fmt.Errorf("task %q: package.state %q is unsupported", task.Name, state)
	}

	manager, missing, err := e.inspectPackages(ctx, host, names)
	if err != nil {
		return nil, err
	}
	if len(missing) == 0 {
		return []string{"no changes"}, nil
	}
	if e.opts.DryRun {
		return []string{fmt.Sprintf("would install packages via %s: %s", manager, strings.Join(missing, ", "))}, nil
	}

	packages := make([]string, 0, len(missing))
	for _, item := range missing {
		packages = append(packages, shellQuote(item))
	}
	script := fmt.Sprintf(`set -eu
%s
manager=%s
case "$manager" in
	apt)
		run_root apt-get update -y >/dev/null
		run_root env DEBIAN_FRONTEND=noninteractive apt-get install -y %s
		;;
	dnf)
		run_root dnf install -y %s
		;;
	yum)
		run_root yum install -y %s
		;;
	*)
		echo "unsupported package manager: $manager" >&2
		exit 1
		;;
esac
`, remoteHelpers, shellQuote(manager), strings.Join(packages, " "), strings.Join(packages, " "), strings.Join(packages, " "))
	if _, _, err := e.runSSHScript(ctx, host, script); err != nil {
		return nil, err
	}

	return []string{fmt.Sprintf("installed packages via %s: %s", manager, strings.Join(missing, ", "))}, nil
}

func (e *Engine) runInlineFileTask(ctx context.Context, host config.Host, task config.Task, vars map[string]any) ([]string, error) {
	dest, err := renderString(task.File.Path, vars)
	if err != nil {
		return nil, err
	}
	content, err := renderString(task.File.Content, vars)
	if err != nil {
		return nil, err
	}
	mode := task.File.Mode
	if mode == "" {
		mode = "0644"
	}

	return e.reconcileRemoteFile(ctx, host, "file", dest, mode, []byte(content), true)
}

func (e *Engine) runTemplateTask(ctx context.Context, host config.Host, task config.Task, vars map[string]any) ([]string, error) {
	src, err := renderString(task.Template.Src, vars)
	if err != nil {
		return nil, err
	}
	dest, err := renderString(task.Template.Dest, vars)
	if err != nil {
		return nil, err
	}
	srcPath := resolveTaskPath(task.BaseDir, src)
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return nil, fmt.Errorf("read template %s: %w", srcPath, err)
	}
	rendered, err := renderTemplateBytes(data, vars)
	if err != nil {
		return nil, fmt.Errorf("render template %s: %w", srcPath, err)
	}

	mode := task.Template.Mode
	if mode == "" {
		mode = "0644"
	}
	return e.reconcileRemoteFile(ctx, host, "template", dest, mode, rendered, true)
}

func (e *Engine) runCopyTask(ctx context.Context, host config.Host, task config.Task, vars map[string]any) ([]string, error) {
	src, err := renderString(task.Copy.Src, vars)
	if err != nil {
		return nil, err
	}
	dest, err := renderString(task.Copy.Dest, vars)
	if err != nil {
		return nil, err
	}
	srcPath := resolveTaskPath(task.BaseDir, src)
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return nil, fmt.Errorf("read copy source %s: %w", srcPath, err)
	}
	info, err := os.Stat(srcPath)
	if err != nil {
		return nil, fmt.Errorf("stat copy source %s: %w", srcPath, err)
	}

	mode := fmt.Sprintf("%04o", info.Mode().Perm())
	return e.reconcileRemoteFile(ctx, host, fmt.Sprintf("copied file from %s", src), dest, mode, data, false)
}

func (e *Engine) runDirectoryTask(ctx context.Context, host config.Host, task config.Task, vars map[string]any) ([]string, error) {
	path, err := renderString(task.Directory.Path, vars)
	if err != nil {
		return nil, err
	}
	mode := task.Directory.Mode
	if mode == "" {
		mode = "0755"
	}
	normalizedMode := normalizeMode(mode)

	stat, err := e.remoteStat(ctx, host, path)
	if err != nil {
		return nil, err
	}

	if stat.Exists && !stat.IsDir {
		return nil, fmt.Errorf("%s exists but is not a directory", path)
	}
	needsCreate := !stat.Exists
	needsMode := stat.Exists && stat.Mode != normalizedMode
	if !needsCreate && !needsMode {
		return []string{"no changes"}, nil
	}

	if e.opts.DryRun {
		lines := []string{}
		if needsCreate {
			lines = append(lines, fmt.Sprintf("would create directory %s with mode %s", path, mode))
		}
		if needsMode {
			lines = append(lines, fmt.Sprintf("would chmod directory %s from %s to %s", path, stat.Mode, mode))
		}
		return lines, nil
	}

	script := fmt.Sprintf(`set -eu
%s
path=%s
mode=%s
run_root mkdir -p "$path"
run_root chmod "$mode" "$path"
`, remoteHelpers, shellQuote(path), shellQuote(normalizedMode))
	if _, _, err := e.runSSHScript(ctx, host, script); err != nil {
		return nil, err
	}

	lines := []string{}
	if needsCreate {
		lines = append(lines, fmt.Sprintf("created directory %s", path))
	}
	if needsMode {
		lines = append(lines, fmt.Sprintf("chmod directory %s to %s", path, mode))
	}
	return lines, nil
}

func (e *Engine) runSyncTask(ctx context.Context, host config.Host, task config.Task, vars map[string]any) ([]string, error) {
	src, err := renderString(task.Sync.Src, vars)
	if err != nil {
		return nil, err
	}
	dest, err := renderString(task.Sync.Dest, vars)
	if err != nil {
		return nil, err
	}
	srcPath := resolveTaskPath(task.BaseDir, src)
	info, err := os.Stat(srcPath)
	if err != nil {
		return nil, fmt.Errorf("stat sync source %s: %w", srcPath, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("sync source %s is not a directory", srcPath)
	}

	output, err := e.runRsync(ctx, host, srcPath, dest, e.opts.DryRun)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return []string{"no changes"}, nil
	}

	lines := []string{}
	if e.opts.DryRun {
		lines = append(lines, fmt.Sprintf("would sync directory %s -> %s", src, dest))
	} else {
		lines = append(lines, fmt.Sprintf("synced directory %s -> %s", src, dest))
	}
	lines = append(lines, trimmed)
	return lines, nil
}

func (e *Engine) runCommandTask(ctx context.Context, host config.Host, task config.Task, vars map[string]any) ([]string, error) {
	command, err := renderString(task.Command.Cmd, vars)
	if err != nil {
		return nil, err
	}
	if e.opts.DryRun {
		return []string{fmt.Sprintf("would run command: %s", command)}, nil
	}

	stdout, _, err := e.runSSHScript(ctx, host, "set -e\n"+command+"\n")
	if err != nil {
		return nil, err
	}
	lines := []string{fmt.Sprintf("ran command: %s", command)}
	if trimmed := strings.TrimSpace(stdout); trimmed != "" {
		lines = append(lines, trimmed)
	}
	return lines, nil
}

func (e *Engine) runServiceTask(ctx context.Context, host config.Host, task config.Task, vars map[string]any) ([]string, error) {
	name, err := renderString(task.Service.Name, vars)
	if err != nil {
		return nil, err
	}
	state, err := renderString(task.Service.State, vars)
	if err != nil {
		return nil, err
	}
	state = strings.TrimSpace(state)
	switch state {
	case "started", "stopped", "restarted":
	default:
		return nil, fmt.Errorf("task %q: service.state %q is unsupported", task.Name, state)
	}

	active, err := e.serviceActive(ctx, host, name)
	if err != nil {
		return nil, err
	}

	changed := state == "restarted" || (state == "started" && !active) || (state == "stopped" && active)
	if !changed {
		return []string{"no changes"}, nil
	}
	if e.opts.DryRun {
		action := state
		if state == "started" {
			action = "start"
		}
		if state == "stopped" {
			action = "stop"
		}
		if state == "restarted" {
			action = "restart"
		}
		return []string{fmt.Sprintf("would %s service %s", action, name)}, nil
	}

	action := state
	if state == "started" {
		action = "start"
	}
	if state == "stopped" {
		action = "stop"
	}
	if state == "restarted" {
		action = "restart"
	}
	script := fmt.Sprintf(`set -eu
%s
run_root systemctl %s %s
`, remoteHelpers, action, shellQuote(name))
	if _, _, err := e.runSSHScript(ctx, host, script); err != nil {
		return nil, err
	}

	return []string{fmt.Sprintf("ran systemctl %s for %s", action, name)}, nil
}

func (e *Engine) inspectPackages(ctx context.Context, host config.Host, packages []string) (string, []string, error) {
	quoted := make([]string, 0, len(packages))
	for _, item := range packages {
		quoted = append(quoted, shellQuote(item))
	}
	script := fmt.Sprintf(`set -eu
if command -v apt-get >/dev/null 2>&1; then
	manager=apt
elif command -v dnf >/dev/null 2>&1; then
	manager=dnf
elif command -v yum >/dev/null 2>&1; then
	manager=yum
else
	echo "unsupported package manager" >&2
	exit 1
fi
printf 'manager=%%s\n' "$manager"
for pkg in %s; do
	case "$manager" in
		apt)
			if ! dpkg -s "$pkg" >/dev/null 2>&1; then
				printf 'missing=%%s\n' "$pkg"
			fi
			;;
		dnf|yum)
			if ! rpm -q "$pkg" >/dev/null 2>&1; then
				printf 'missing=%%s\n' "$pkg"
			fi
			;;
	esac
done
`, strings.Join(quoted, " "))
	stdout, _, err := e.runSSHScript(ctx, host, script)
	if err != nil {
		return "", nil, err
	}

	manager := ""
	missing := []string{}
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		switch {
		case strings.HasPrefix(line, "manager="):
			manager = strings.TrimPrefix(line, "manager=")
		case strings.HasPrefix(line, "missing="):
			missing = append(missing, strings.TrimPrefix(line, "missing="))
		}
	}
	if manager == "" {
		return "", nil, errors.New("failed to detect remote package manager")
	}
	return manager, missing, nil
}

func (e *Engine) reconcileRemoteFile(ctx context.Context, host config.Host, label, dest, mode string, data []byte, showDiff bool) ([]string, error) {
	mode = normalizeMode(mode)
	tempFile, err := writeTempFile(data)
	if err != nil {
		return nil, err
	}
	defer os.Remove(tempFile)

	localHash, err := sha256File(tempFile)
	if err != nil {
		return nil, err
	}

	stat, err := e.remoteStat(ctx, host, dest)
	if err != nil {
		return nil, err
	}

	remoteHash := ""
	if stat.Exists {
		remoteHash, err = e.remoteFileHash(ctx, host, dest)
		if err != nil {
			return nil, err
		}
	}

	contentChanged := !stat.Exists || remoteHash != localHash
	modeChanged := mode != "" && (!stat.Exists || stat.Mode != mode)
	if !contentChanged && !modeChanged {
		return []string{"no changes"}, nil
	}

	if e.opts.DryRun {
		lines := []string{}
		if contentChanged {
			lines = append(lines, fmt.Sprintf("would update %s %s", label, dest))
			if showDiff {
				diffText, err := e.buildRemoteDiff(ctx, host, dest, tempFile, stat.Exists)
				if err != nil {
					return nil, err
				}
				if diffText != "" {
					lines = append(lines, diffText)
				}
			}
		}
		if modeChanged && stat.Exists {
			lines = append(lines, fmt.Sprintf("would chmod %s %s from %s to %s", label, dest, stat.Mode, mode))
		}
		return lines, nil
	}

	if !contentChanged && modeChanged {
		script := fmt.Sprintf(`set -eu
%s
run_root chmod %s %s
`, remoteHelpers, shellQuote(mode), shellQuote(dest))
		if _, _, err := e.runSSHScript(ctx, host, script); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("chmod %s %s to %s", label, dest, mode)}, nil
	}

	remoteTemp := fmt.Sprintf("/tmp/overix-%d", time.Now().UnixNano())
	if err := e.scpFile(ctx, host, tempFile, remoteTemp); err != nil {
		return nil, err
	}

	installMode := mode
	if installMode == "" {
		if stat.Exists && stat.Mode != "" {
			installMode = stat.Mode
		} else {
			installMode = "0644"
		}
	}

	script := fmt.Sprintf(`set -eu
%s
dest=%s
temp=%s
mode=%s
trap 'rm -f "$temp"' EXIT
run_root mkdir -p "$(dirname "$dest")"
run_root install -m "$mode" "$temp" "$dest"
`, remoteHelpers, shellQuote(dest), shellQuote(remoteTemp), shellQuote(installMode))
	if _, _, err := e.runSSHScript(ctx, host, script); err != nil {
		return nil, err
	}

	return []string{fmt.Sprintf("updated %s %s", label, dest)}, nil
}

func (e *Engine) remoteStat(ctx context.Context, host config.Host, path string) (remoteStat, error) {
	script := fmt.Sprintf(`set -eu
%s
path=%s
if [ -d "$path" ]; then
	printf 'kind=dir\nmode=%%s\n' "$(mode_of "$path")"
elif [ -f "$path" ]; then
	printf 'kind=file\nmode=%%s\n' "$(mode_of "$path")"
else
	exit 44
fi
`, remoteHelpers, shellQuote(path))
	stdout, _, err := e.runSSHScript(ctx, host, script)
	if err != nil {
		if exitCodeIs(err, 44) {
			return remoteStat{}, nil
		}
		return remoteStat{}, err
	}

	info := remoteStat{Exists: true}
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		switch {
		case line == "kind=dir":
			info.IsDir = true
		case line == "kind=file":
			info.IsDir = false
		case strings.HasPrefix(line, "mode="):
			info.Mode = normalizeMode(strings.TrimPrefix(line, "mode="))
		}
	}
	return info, nil
}

func (e *Engine) remoteFileHash(ctx context.Context, host config.Host, path string) (string, error) {
	script := fmt.Sprintf(`set -eu
%s
path=%s
if [ ! -f "$path" ]; then
	exit 44
fi
hash_file "$path"
`, remoteHelpers, shellQuote(path))
	stdout, _, err := e.runSSHScript(ctx, host, script)
	if err != nil {
		if exitCodeIs(err, 44) {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(stdout), nil
}

func (e *Engine) remoteFileContent(ctx context.Context, host config.Host, path string) ([]byte, bool, error) {
	script := fmt.Sprintf(`set -eu
path=%s
if [ ! -f "$path" ]; then
	exit 44
fi
cat "$path"
`, shellQuote(path))
	stdout, _, err := e.runSSHScript(ctx, host, script)
	if err != nil {
		if exitCodeIs(err, 44) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return []byte(stdout), true, nil
}

func (e *Engine) serviceActive(ctx context.Context, host config.Host, name string) (bool, error) {
	script := fmt.Sprintf(`name=%s
if ! command -v systemctl >/dev/null 2>&1; then
	echo "systemctl is required" >&2
	exit 1
fi
if systemctl is-active --quiet "$name"; then
	echo active
else
	echo inactive
fi
`, shellQuote(name))
	stdout, _, err := e.runSSHScript(ctx, host, script)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(stdout) == "active", nil
}

func (e *Engine) buildRemoteDiff(ctx context.Context, host config.Host, remotePath, desiredPath string, exists bool) (string, error) {
	currentPath := "/dev/null"
	if exists {
		data, found, err := e.remoteFileContent(ctx, host, remotePath)
		if err != nil {
			return "", err
		}
		if found {
			tempFile, err := writeTempFile(data)
			if err != nil {
				return "", err
			}
			defer os.Remove(tempFile)
			currentPath = tempFile
		}
	}

	cmd := exec.CommandContext(ctx, "diff", "-u", "--label", remotePath, "--label", remotePath+".new", currentPath, desiredPath)
	output, err := cmd.CombinedOutput()
	if err == nil {
		return "", nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return string(output), nil
	}
	return "", fmt.Errorf("run diff: %w", err)
}

func (e *Engine) runSSHScript(ctx context.Context, host config.Host, script string) (string, string, error) {
	cmd := exec.CommandContext(ctx, "ssh", "-o", "BatchMode=yes", "-T", host.Name, "sh", "-s")
	cmd.Stdin = strings.NewReader(script)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		exitCode := 1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		}
		return stdout.String(), stderr.String(), &commandFailure{
			Command:  "ssh",
			ExitCode: exitCode,
			Stderr:   strings.TrimSpace(stderr.String()),
			Err:      err,
		}
	}

	return stdout.String(), stderr.String(), nil
}

func (e *Engine) scpFile(ctx context.Context, host config.Host, localPath, remotePath string) error {
	cmd := exec.CommandContext(ctx, "scp", "-q", localPath, fmt.Sprintf("%s:%s", host.Name, remotePath))
	output, err := cmd.CombinedOutput()
	if err != nil {
		exitCode := 1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		}
		return &commandFailure{
			Command:  "scp",
			ExitCode: exitCode,
			Stderr:   strings.TrimSpace(string(output)),
			Err:      err,
		}
	}
	return nil
}

func (e *Engine) runRsync(ctx context.Context, host config.Host, sourceDir, dest string, dryRun bool) (string, error) {
	destParent := filepath.Dir(dest)
	remoteSetup := fmt.Sprintf(`set -eu
%s
run_root mkdir -p %s
if [ "$(id -u)" -eq 0 ]; then
	exec rsync
elif command -v sudo >/dev/null 2>&1; then
	exec sudo rsync
else
	exec rsync
fi
`, remoteHelpers, shellQuote(destParent))

	args := []string{
		"-az",
		"--delete",
		"-i",
		"-e", "ssh",
		"--rsync-path", "sh -lc " + shellQuote(remoteSetup),
	}
	if dryRun {
		args = append(args, "-n")
	}
	args = append(args, ensureTrailingSlash(sourceDir), fmt.Sprintf("%s:%s", host.Name, dest))

	cmd := exec.CommandContext(ctx, "rsync", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		exitCode := 1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		}
		return "", &commandFailure{
			Command:  "rsync",
			ExitCode: exitCode,
			Stderr:   strings.TrimSpace(string(output)),
			Err:      err,
		}
	}
	return string(output), nil
}

func renderString(input string, vars map[string]any) (string, error) {
	tmpl, err := template.New("value").Option("missingkey=error").Parse(input)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, vars); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func renderTemplateBytes(data []byte, vars map[string]any) ([]byte, error) {
	rendered, err := renderString(string(data), vars)
	if err != nil {
		return nil, err
	}
	return []byte(rendered), nil
}

func resolveTaskPath(baseDir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Clean(filepath.Join(baseDir, path))
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

func normalizeMode(mode string) string {
	mode = strings.TrimSpace(mode)
	mode = strings.TrimLeft(mode, "0")
	if mode == "" {
		return "0"
	}
	return mode
}

func writeTempFile(data []byte) (string, error) {
	file, err := os.CreateTemp("", "overix-*")
	if err != nil {
		return "", fmt.Errorf("create temp file: %w", err)
	}
	defer file.Close()

	if _, err := file.Write(data); err != nil {
		return "", fmt.Errorf("write temp file: %w", err)
	}
	return file.Name(), nil
}

func sha256File(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func ensureTrailingSlash(path string) string {
	if strings.HasSuffix(path, string(filepath.Separator)) {
		return path
	}
	return path + string(filepath.Separator)
}

func exitCodeIs(err error, code int) bool {
	var failure *commandFailure
	return errors.As(err, &failure) && failure.ExitCode == code
}
