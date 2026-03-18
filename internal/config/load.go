package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
)

func LoadPlan(groupFile string) (*Plan, error) {
	groupPath, err := filepath.Abs(groupFile)
	if err != nil {
		return nil, fmt.Errorf("resolve group file: %w", err)
	}

	rootDir, err := findProjectRoot(filepath.Dir(groupPath))
	if err != nil {
		return nil, err
	}

	group, err := loadGroup(groupPath)
	if err != nil {
		return nil, err
	}
	if group.Target == "" {
		return nil, fmt.Errorf("group file %s: target is required", groupPath)
	}
	if len(group.Include) == 0 {
		return nil, fmt.Errorf("group file %s: include is required", groupPath)
	}
	if group.Vars == nil {
		group.Vars = map[string]any{}
	}

	inventory, err := loadInventory(filepath.Join(rootDir, "inventory.yml"))
	if err != nil {
		return nil, err
	}

	hosts := make([]Host, 0, len(inventory.Hosts))
	for name, host := range inventory.Hosts {
		host.Name = name
		if host.Group == group.Target {
			if host.Connection == "" {
				host.Connection = "ssh"
			}
			hosts = append(hosts, host)
		}
	}
	if len(hosts) == 0 {
		return nil, fmt.Errorf("no hosts found for target group %q", group.Target)
	}
	sort.Slice(hosts, func(i, j int) bool {
		return hosts[i].Name < hosts[j].Name
	})

	var tasks []Task
	for _, include := range group.Include {
		taskPath, err := resolveIncludePath(rootDir, filepath.Dir(groupPath), include)
		if err != nil {
			return nil, err
		}
		loaded, err := loadTasks(taskPath)
		if err != nil {
			return nil, err
		}
		for i := range loaded {
			loaded[i].BaseDir = filepath.Dir(taskPath)
			loaded[i].Source = taskPath
			loaded[i].Index = len(tasks) + i
			if loaded[i].Name == "" {
				loaded[i].Name = fmt.Sprintf("%s:%d", filepath.Base(taskPath), i+1)
			}
			if err := loaded[i].Validate(); err != nil {
				return nil, err
			}
		}
		tasks = append(tasks, loaded...)
	}

	return &Plan{
		RootDir: rootDir,
		Group:   group,
		Hosts:   hosts,
		Tasks:   tasks,
		Vars:    group.Vars,
	}, nil
}

func findProjectRoot(startDir string) (string, error) {
	dir := startDir
	for {
		inventoryPath := filepath.Join(dir, "inventory.yml")
		if _, err := os.Stat(inventoryPath); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("inventory.yml not found from %s upward", startDir)
		}
		dir = parent
	}
}

func loadInventory(path string) (Inventory, error) {
	var inventory Inventory
	if err := loadYAML(path, &inventory); err != nil {
		return Inventory{}, fmt.Errorf("load inventory %s: %w", path, err)
	}
	if len(inventory.Hosts) == 0 {
		return Inventory{}, fmt.Errorf("inventory %s: hosts is required", path)
	}
	return inventory, nil
}

func loadGroup(path string) (GroupFile, error) {
	var group GroupFile
	if err := loadYAML(path, &group); err != nil {
		return GroupFile{}, fmt.Errorf("load group file %s: %w", path, err)
	}
	return group, nil
}

func loadTasks(path string) ([]Task, error) {
	var tasksFile TasksFile
	if err := loadYAML(path, &tasksFile); err != nil {
		return nil, fmt.Errorf("load tasks file %s: %w", path, err)
	}
	if len(tasksFile.Tasks) == 0 {
		return nil, fmt.Errorf("tasks file %s: tasks is required", path)
	}
	return tasksFile.Tasks, nil
}

func resolveIncludePath(rootDir, groupDir, include string) (string, error) {
	candidates := []string{}
	if filepath.IsAbs(include) {
		candidates = append(candidates, include)
	} else {
		candidates = append(candidates, filepath.Join(rootDir, include))
		candidates = append(candidates, filepath.Join(groupDir, include))
	}

	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return filepath.Abs(candidate)
		}
	}

	return "", fmt.Errorf("unable to resolve include path %q", include)
}

func loadYAML(path string, out any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(data, out); err != nil {
		return err
	}
	return nil
}
