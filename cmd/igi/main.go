package main

import (
	"fmt"
	"igotit/internal/igi"
	"igotit/internal/setup"
	"os"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "setup" {
		os.Exit(setup.Run(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := igi.Run(cwd, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	if code != 0 {
		os.Exit(code)
	}
	if len(os.Args) > 1 && os.Args[1] == "init" && isInteractiveInit(os.Args[2:]) {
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
