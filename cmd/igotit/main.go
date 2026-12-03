package main

import (
	"fmt"
	"igotit/internal/igotit"
	"igotit/internal/setup"
	"io"
	"os"
	"strings"
)

func main() {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "igotit: %v\n", err)
		os.Exit(1)
	}
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "add-agents":
			os.Exit(setup.RunAddAgents(cwd, args[1:], os.Stdout, os.Stderr))
		case "remove-agents":
			os.Exit(setup.RunRemoveAgents(cwd, args[1:], os.Stdout, os.Stderr))
		case "help":
			if len(args) == 2 && args[1] == "add-agents" {
				os.Exit(setup.RunAddAgents(cwd, []string{"--help"}, os.Stdout, os.Stderr))
			}
			if len(args) == 2 && args[1] == "remove-agents" {
				os.Exit(setup.RunRemoveAgents(cwd, []string{"--help"}, os.Stdout, os.Stderr))
			}
		}
	}
	if initArgs, ok := extractInitArgs(args); ok {
		initStore := func(project string) int {
			return igotit.Run(project, []string{"init"}, os.Stdin, io.Discard, os.Stderr)
		}
		os.Exit(setup.RunInit(cwd, initArgs, initStore, os.Stdout, os.Stderr))
	}
	os.Exit(igotit.Run(cwd, args, os.Stdin, os.Stdout, os.Stderr))
}

func extractInitArgs(args []string) ([]string, bool) {
	var forwarded []string
	found := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !found {
			if a == "--path" && i+1 < len(args) {
				forwarded = append(forwarded, a, args[i+1])
				i++
				continue
			}
			if strings.HasPrefix(a, "--path=") {
				forwarded = append(forwarded, a)
				continue
			}
			if a == "init" {
				found = true
				continue
			}
			return nil, false
		}
		if a == "--help" || a == "-h" {
			return nil, false
		}
		forwarded = append(forwarded, a)
	}
	return forwarded, found
}
