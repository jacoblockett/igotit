package main

import (
	"fmt"
	"igotit/internal/igi"
	"os"
)

func main() {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(igi.Run(cwd, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
