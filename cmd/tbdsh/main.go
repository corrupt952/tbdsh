package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var version = "0.1.0"

func main() {
	os.Exit(run(os.Args[0], os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(progName string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		if command, ok := credentialCommands[args[0]]; ok {
			return command(args[1:], stdout, stderr)
		}
	}
	o, err := parseOptions(args, stderr)
	if err != nil {
		return 2
	}
	o.progName = progName
	startedAsLoginShell := strings.HasPrefix(filepath.Base(progName), "-")
	o.login = o.login || startedAsLoginShell
	switch {
	case o.showVersion:
		fmt.Fprintf(stdout, "tbdsh %s\n", version)
		return 0
	case o.workerMode:
		return runWorker(o.worker, stdout, stderr)
	}
	return newShell(o, stdin, stdout, stderr).run()
}
