package main

import (
	"fmt"
	"igotit/internal/igotit"
	"igotit/internal/setup"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "igotit: %v\n", err)
		os.Exit(1)
	}
	base, args, err := parseGlobalPath(cwd, os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "igotit: %v\n", err)
		os.Exit(2)
	}
	if len(args) > 0 {
		switch args[0] {
		case "add-agents":
			os.Exit(setup.RunAddAgents(base, args[1:], os.Stdout, os.Stderr))
		case "remove-agents":
			os.Exit(setup.RunRemoveAgents(base, args[1:], os.Stdout, os.Stderr))
		case "init":
			if !hasHelpFlag(args[1:]) {
				initStore := func(project string) int {
					return igotit.Run(project, []string{"init"}, os.Stdin, io.Discard, os.Stderr)
				}
				os.Exit(setup.RunInit(base, args[1:], initStore, os.Stdout, os.Stderr))
			}
		case "help":
			if len(args) == 2 && args[1] == "add-agents" {
				os.Exit(setup.RunAddAgents(base, []string{"--help"}, os.Stdout, os.Stderr))
			}
			if len(args) == 2 && args[1] == "remove-agents" {
				os.Exit(setup.RunRemoveAgents(base, []string{"--help"}, os.Stdout, os.Stderr))
			}
		}
	}
	os.Exit(igotit.Run(base, args, os.Stdin, os.Stdout, os.Stderr))
}

func parseGlobalPath(cwd string, args []string) (string, []string, error) {
	pathOverride := ""
	i := 0
	for i < len(args) {
		a := args[i]
		if a == "--path" {
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("--path requires a value")
			}
			pathOverride = args[i+1]
			i += 2
			continue
		}
		if strings.HasPrefix(a, "--path=") {
			pathOverride = strings.TrimPrefix(a, "--path=")
			i++
			continue
		}
		break
	}
	rest := args[i:]
	if pathOverride == "" {
		return cwd, rest, nil
	}
	p := pathOverride
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	p, err := filepath.Abs(p)
	if err != nil {
		return "", nil, err
	}
	if filepath.Base(p) == ".igotit" {
		p = filepath.Dir(p)
	}
	return p, rest, nil
}

func hasHelpFlag(args []string) bool {
	for _, a := range args {
		if a == "--help" || a == "-h" {
			return true
		}
	}
	return false
}
