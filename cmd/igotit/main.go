package main

import (
	"fmt"
	"igotit/internal/igotit"
	"igotit/internal/setup"
	"os"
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
	code := igotit.Run(cwd, args, os.Stdin, os.Stdout, os.Stderr)
	if code != 0 {
		os.Exit(code)
	}
	if len(args) > 0 && args[0] == "init" && isInteractiveInit(args[1:]) {
		os.Exit(setup.RunInit(cwd, os.Stdin, os.Stdout, os.Stderr))
	}
	os.Exit(0)
}

func isInteractiveInit(args []string) bool {
	for _, a := range args {
		if a == "--quiet" || a == "-q" || a == "--help" || a == "-h" {
			return false
		}
	}
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
