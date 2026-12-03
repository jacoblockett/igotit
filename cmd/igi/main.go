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
	os.Exit(igi.Run(cwd, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
