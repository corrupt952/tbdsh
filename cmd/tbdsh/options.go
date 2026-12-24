package main

import (
	"flag"
	"io"
)

type options struct {
	progName    string
	command     string
	commandSet  bool
	script      []string
	login       bool
	noConfig    bool
	format      string
	rawUnits    bool
	showStats   bool
	maxRows     int
	maxRowsSet  bool
	showVersion bool
	workerMode  bool
	worker      workerOptions
}

type workerOptions struct {
	listen       string
	node         string
	caPath       string
	certPath     string
	keyPath      string
	requireLease bool
}

func parseOptions(args []string, stderr io.Writer) (options, error) {
	var o options
	fs := flag.NewFlagSet("tbdsh", flag.ContinueOnError)
	fs.SetOutput(stderr)

	fs.StringVar(&o.command, "c", "", "execute command string and exit")
	fs.BoolVar(&o.login, "l", false, "run as a login shell")
	fs.BoolVar(&o.login, "login", false, "run as a login shell")
	fs.BoolVar(&o.noConfig, "no-config", false, "skip loading ~/.config/tbdsh/config.rsh")
	fs.StringVar(&o.format, "format", "table", "output format: table|json|csv|tsv|ltsv|md")
	fs.BoolVar(&o.rawUnits, "raw", false, "print raw numeric bytes/ns instead of human-readable units")
	fs.BoolVar(&o.showStats, "stats", false, "print [rows=N elapsed=...] to stderr")
	fs.IntVar(&o.maxRows, "max-rows", -1, "maximum number of table rows to print (0 = unlimited)")
	fs.BoolVar(&o.showVersion, "version", false, "print version and exit")

	fs.BoolVar(&o.workerMode, "worker", false, "run as a remote mTLS worker node")
	fs.StringVar(&o.worker.listen, "listen", "", "worker listen address (e.g. :9443)")
	fs.StringVar(&o.worker.node, "node", "", "worker node name")
	fs.StringVar(&o.worker.caPath, "ca", "", "CA certificate path for mTLS")
	fs.StringVar(&o.worker.certPath, "cert", "", "worker certificate path for mTLS")
	fs.StringVar(&o.worker.keyPath, "key", "", "worker private key path for mTLS")
	fs.BoolVar(&o.worker.requireLease, "require-lease", false, "require valid Ed25519 capability leases")

	if err := fs.Parse(args); err != nil {
		return options{}, err
	}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "c":
			o.commandSet = true
		case "max-rows":
			o.maxRowsSet = true
		}
	})
	o.script = fs.Args()
	return o, nil
}
