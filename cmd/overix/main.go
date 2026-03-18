package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/inamuu/overix/internal/config"
	"github.com/inamuu/overix/internal/engine"
	"github.com/inamuu/overix/internal/version"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		printUsage(os.Stderr)
		return 2
	}

	switch args[0] {
	case "apply":
		return runApply(args[1:])
	case "version", "--version", "-v":
		fmt.Fprintln(os.Stdout, version.Version)
		return 0
	case "help", "--help", "-h":
		printUsage(os.Stdout)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", args[0])
		printUsage(os.Stderr)
		return 2
	}
}

func runApply(args []string) int {
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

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
		fmt.Fprintln(os.Stderr, "apply requires -f or --file")
		return 2
	}

	plan, err := config.LoadPlan(groupFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load plan: %v\n", err)
		return 1
	}

	hosts, err := plan.SelectHosts(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to resolve target hosts: %v\n", err)
		return 1
	}

	runner := engine.New(os.Stdout, engine.Options{
		DryRun:  dryRun,
		Workers: 5,
	})
	if err := runner.Apply(context.Background(), hosts, plan.Tasks, plan.Vars); err != nil {
		fmt.Fprintf(os.Stderr, "apply failed: %v\n", err)
		return 1
	}

	return 0
}

func printUsage(out *os.File) {
	fmt.Fprintln(out, "Usage:")
	fmt.Fprintln(out, "  overix apply -f group/web.yml [--dry-run] [--target web1,web2]")
	fmt.Fprintln(out, "  overix version")
}
