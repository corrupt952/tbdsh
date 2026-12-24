package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	rnet "github.com/corrupt952/tbdsh/internal/net"
)

var credentialCommands = map[string]func(args []string, stdout, stderr io.Writer) int{
	"init-ca":     runInitCA,
	"issue-cert":  runIssueCert,
	"issue-lease": runIssueLease,
}

func anyBlank(values ...string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return true
		}
	}
	return false
}

func runInitCA(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("init-ca", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("out", "", "output directory for ca.crt and ca.key")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if anyBlank(*outDir) {
		fmt.Fprintln(stderr, "tbdsh init-ca: --out is required")
		return 2
	}
	if err := rnet.InitCA(*outDir); err != nil {
		fmt.Fprintf(stderr, "tbdsh init-ca: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "initialized CA in %s\n", *outDir)
	return 0
}

func runIssueCert(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("issue-cert", flag.ContinueOnError)
	fs.SetOutput(stderr)
	caDir := fs.String("ca-dir", "", "CA directory containing ca.crt and ca.key")
	name := fs.String("name", "", "certificate common name")
	server := fs.Bool("server", false, "issue a server certificate")
	hosts := fs.String("hosts", "", "comma-separated IP SANs")
	outDir := fs.String("out", "", "output directory for <name>.crt and <name>.key")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if anyBlank(*caDir, *name, *outDir) {
		fmt.Fprintln(stderr, "tbdsh issue-cert: --ca-dir, --name, and --out are required")
		return 2
	}
	role := "client"
	if *server {
		role = "server"
	}
	if err := rnet.IssueCert(*caDir, *name, role, *hosts, *outDir); err != nil {
		fmt.Fprintf(stderr, "tbdsh issue-cert: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "issued %s certificate %s in %s\n", role, *name, *outDir)
	return 0
}

func runIssueLease(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("issue-lease", flag.ContinueOnError)
	fs.SetOutput(stderr)
	caDir := fs.String("ca-dir", "", "CA directory containing ca.crt and ca.key")
	subject := fs.String("sub", "", "subject name")
	node := fs.String("node", "*", "target node name (default *)")
	ops := fs.String("ops", "*", "comma-separated authorized ops (default *)")
	ttlText := fs.String("ttl", "1h", "lease TTL duration (e.g. 1h, 30m)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if anyBlank(*caDir, *subject) {
		fmt.Fprintln(stderr, "tbdsh issue-lease: --ca-dir and --sub are required")
		return 2
	}
	ttl, err := time.ParseDuration(*ttlText)
	if err != nil {
		fmt.Fprintf(stderr, "tbdsh issue-lease: invalid --ttl %q: %v\n", *ttlText, err)
		return 2
	}
	token, err := rnet.IssueLease(*caDir, *subject, *node, splitOps(*ops), ttl)
	if err != nil {
		fmt.Fprintf(stderr, "tbdsh issue-lease: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, token)
	return 0
}

func splitOps(list string) []string {
	var ops []string
	for _, op := range strings.Split(list, ",") {
		if op = strings.TrimSpace(op); op != "" {
			ops = append(ops, op)
		}
	}
	if len(ops) == 0 {
		return []string{"*"}
	}
	return ops
}
