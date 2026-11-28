//go:build !linux

package main

import (
	"fmt"
	"os"
)

func main() { fmt.Fprintln(os.Stderr, "pack supervisor currently requires Linux"); os.Exit(1) }
