package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/inamuu/overix/internal/config"
	"github.com/inamuu/overix/internal/engine"
	"github.com/inamuu/overix/internal/scaffold"
	"github.com/inamuu/overix/internal/version"
)

var (
	stdout io.Writer = os.Stdout
	stderr io.Writer = os.Stderr
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}

	switch args[0] {
	case "init":
		return runInit(args[1:])
	case "apply":
		return runApply(args[1:])
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, version.Version)
		return 0
	case "help", "--help", "-h":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func runInit(args []string) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var dir string
	fs.StringVar(&dir, "dir", ".", "directory to initialize")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	result, err := scaffold.Init(dir)
	if err != nil {
		fmt.Fprintf(stderr, "failed to initialize project: %v\n", err)
		return 1
	}

	if len(result.Created) == 0 {
		fmt.Fprintf(stdout, "overix project already initialized in %s\n", result.RootDir)
	} else {
		fmt.Fprintf(stdout, "initialized overix project in %s\n", result.RootDir)
		for _, path := range result.Created {
			fmt.Fprintf(stdout, "created %s\n", path)
		}
	}
	for _, path := range result.Skipped {
		fmt.Fprintf(stdout, "kept existing %s\n", path)
	}
	fmt.Fprintln(stdout, "next: overix apply -f group/web.yml --dry-run")
	return 0
}

func runApply(args []string) int {
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var groupFile string
	var target string
	var dryRun bool

	fs.StringVar(&groupFile, "f", "", "group definition file")
	fs.StringVar(&groupFile, "file", "", "group definition file")
	fs.StringVar(&target, "target", "", "target host/group filter (comma separated)")
	fs.BoolVar(&dryRun, "dry-run", false, "show planned changes without applying them")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if groupFile == "" {
		fmt.Fprintln(stderr, "apply requires -f or --file")
		return 2
	}

	plan, err := config.LoadPlan(groupFile)
	if err != nil {
		fmt.Fprintf(stderr, "failed to load plan: %v\n", err)
		return 1
	}

	hosts, err := plan.SelectHosts(target)
	if err != nil {
		fmt.Fprintf(stderr, "failed to resolve target hosts: %v\n", err)
		return 1
	}

	runner := engine.New(stdout, engine.Options{
		DryRun:  dryRun,
		Workers: 5,
	})
	if err := runner.Apply(context.Background(), hosts, plan.Tasks, plan.Vars); err != nil {
		fmt.Fprintf(stderr, "apply failed: %v\n", err)
		return 1
	}

	return 0
}

func printUsage(out io.Writer) {
	fmt.Fprintln(out, "Usage:")
	fmt.Fprintln(out, "  overix init [--dir .]")
	fmt.Fprintln(out, "  overix apply -f group/web.yml [--dry-run] [--target web1,web2]")
	fmt.Fprintln(out, "  overix version")
}
