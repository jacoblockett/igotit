package main

import (
	"igotit/internal/setup"
	"os"
)

func main() { os.Exit(setup.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }
