package main

import (
	"fmt"
	"os"
)

const usage = `usage: forage <command>

commands:
  collect   fetch new articles from FreshRSS into the local store
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}

	switch os.Args[1] {
	case "collect":
		fmt.Fprintln(os.Stderr, "collect: not implemented")
		os.Exit(1)
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}
