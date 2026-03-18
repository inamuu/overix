package config

import (
	"fmt"
	"sort"
	"strings"
)

type Inventory struct {
	Hosts map[string]Host `yaml:"hosts"`
}

type Host struct {
	Name       string `yaml:"-"`
	Group      string `yaml:"group"`
	Connection string `yaml:"connection"`
	Profile    string `yaml:"profile,omitempty"`
}

type GroupFile struct {
	Target  string         `yaml:"target"`
	Include []string       `yaml:"include"`
	Vars    map[string]any `yaml:"vars"`
}

type TasksFile struct {
	Tasks []Task `yaml:"tasks"`
}

type Task struct {
	Name      string            `yaml:"name"`
	Package   *PackageTask      `yaml:"package,omitempty"`
	File      *FileTask         `yaml:"file,omitempty"`
	Copy      *CopyTask         `yaml:"copy,omitempty"`
	Directory *DirectoryTask    `yaml:"directory,omitempty"`
	Sync      *SyncTask         `yaml:"sync,omitempty"`
	Template  *TemplateTask     `yaml:"template,omitempty"`
	Command   *CommandTask      `yaml:"command,omitempty"`
	Service   *ServiceTask      `yaml:"service,omitempty"`
	BaseDir   string            `yaml:"-"`
	Source    string            `yaml:"-"`
	Index     int               `yaml:"-"`
	Meta      map[string]string `yaml:"-"`
}

type PackageTask struct {
	Names []string `yaml:"names"`
	State string   `yaml:"state,omitempty"`
}

type FileTask struct {
	Path    string `yaml:"path"`
	Content string `yaml:"content"`
	Mode    string `yaml:"mode,omitempty"`
}

type CopyTask struct {
	Src  string `yaml:"src"`
	Dest string `yaml:"dest"`
}

type DirectoryTask struct {
	Path string `yaml:"path"`
	Mode string `yaml:"mode,omitempty"`
}

type SyncTask struct {
	Src  string `yaml:"src"`
	Dest string `yaml:"dest"`
}

type TemplateTask struct {
	Src  string `yaml:"src"`
	Dest string `yaml:"dest"`
	Mode string `yaml:"mode,omitempty"`
}

type CommandTask struct {
	Cmd string `yaml:"cmd"`
}

type ServiceTask struct {
	Name  string `yaml:"name"`
	State string `yaml:"state"`
}

type Plan struct {
	RootDir string
	Group   GroupFile
	Hosts   []Host
	Tasks   []Task
	Vars    map[string]any
}

func (t Task) Kind() string {
	switch {
	case t.Package != nil:
		return "package"
	case t.File != nil:
		return "file"
	case t.Copy != nil:
		return "copy"
	case t.Directory != nil:
		return "directory"
	case t.Sync != nil:
		return "sync"
	case t.Template != nil:
		return "template"
	case t.Command != nil:
		return "command"
	case t.Service != nil:
		return "service"
	default:
		return ""
	}
}

func (t Task) Validate() error {
	modules := 0
	if t.Package != nil {
		modules++
		if len(t.Package.Names) == 0 {
			return fmt.Errorf("task %q: package.names is required", t.Name)
		}
	}
	if t.File != nil {
		modules++
		if t.File.Path == "" {
			return fmt.Errorf("task %q: file.path is required", t.Name)
		}
	}
	if t.Copy != nil {
		modules++
		if t.Copy.Src == "" || t.Copy.Dest == "" {
			return fmt.Errorf("task %q: copy.src and copy.dest are required", t.Name)
		}
	}
	if t.Directory != nil {
		modules++
		if t.Directory.Path == "" {
			return fmt.Errorf("task %q: directory.path is required", t.Name)
		}
	}
	if t.Sync != nil {
		modules++
		if t.Sync.Src == "" || t.Sync.Dest == "" {
			return fmt.Errorf("task %q: sync.src and sync.dest are required", t.Name)
		}
	}
	if t.Template != nil {
		modules++
		if t.Template.Src == "" || t.Template.Dest == "" {
			return fmt.Errorf("task %q: template.src and template.dest are required", t.Name)
		}
	}
	if t.Command != nil {
		modules++
		if strings.TrimSpace(t.Command.Cmd) == "" {
			return fmt.Errorf("task %q: command.cmd is required", t.Name)
		}
	}
	if t.Service != nil {
		modules++
		if t.Service.Name == "" || t.Service.State == "" {
			return fmt.Errorf("task %q: service.name and service.state are required", t.Name)
		}
	}
	if modules != 1 {
		return fmt.Errorf("task %q must contain exactly one module", t.Name)
	}
	return nil
}

func (p Plan) SelectHosts(target string) ([]Host, error) {
	if target == "" {
		return append([]Host(nil), p.Hosts...), nil
	}

	requested := map[string]struct{}{}
	for _, item := range strings.Split(target, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		requested[item] = struct{}{}
	}
	if len(requested) == 0 {
		return append([]Host(nil), p.Hosts...), nil
	}

	all := false
	filtered := make([]Host, 0, len(p.Hosts))
	for _, host := range p.Hosts {
		if _, ok := requested[host.Name]; ok {
			filtered = append(filtered, host)
			continue
		}
		if _, ok := requested[host.Group]; ok {
			all = true
		}
	}
	if all {
		return append([]Host(nil), p.Hosts...), nil
	}
	if len(filtered) == 0 {
		keys := make([]string, 0, len(requested))
		for key := range requested {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		return nil, fmt.Errorf("no hosts matched %s", strings.Join(keys, ", "))
	}

	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].Name < filtered[j].Name
	})
	return filtered, nil
}
