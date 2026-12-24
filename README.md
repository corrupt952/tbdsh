# tbdsh

A shell whose pipelines carry typed tables as well as text, written in [Go](https://go.dev).

- Runs external commands, pipes, redirections and jobs the way a daily shell does.
- Reads CSV, JSON, LTSV, TOML, YAML and the aligned output of other commands as tables, and filters, joins and aggregates them.
- Keeps sizes, durations and timestamps as numbers with a unit, so `where rss_bytes > 100MiB` compares numbers and only the display is formatted.
- Ships as one static binary. The only dependencies are the Go standard library, `golang.org/x/sys` and `golang.org/x/term`.

It does not aim for full POSIX or bash compatibility. Where the two conflict, a syntax that is easy to remember and to pipe wins.

## Install

Build from source with the Go version in [mise.toml](mise.toml):

```sh
make build      # writes ./tbdsh
make install    # moves it to $GOPATH/bin or /usr/local/bin
```

## Usage

```sh
tbdsh                       # interactive shell
tbdsh -c 'ls | take 3'      # run a command string
tbdsh script.rsh a b        # run a script with arguments
echo 'ls' | tbdsh           # run commands from standard input
```

```sh
ps | where rss_bytes > 100MiB | sort -r rss_bytes | take 10
open access.jsonl | where status >= 500 | agg count() avg(latency) by path
docker ps | from-table | where status contains "Up" | select names, status
ls | each { wc -l $row.path }
du -d 1 ~/src | sort disk_bytes desc | to-csv > usage.csv
```

`help` lists every builtin with a one-line summary.

### Tables

| Purpose | Commands |
|---|---|
| Read the system | `ls`, `du`, `df`, `ps`, `ports`, `grep`, `http` |
| Read files and text | `open`, `lines`, `from-csv`, `from-json`, `from-ltsv`, `from-toml`, `from-yaml`, `from-table` |
| Transform | `where`, `select`, `drop`, `rename`, `derive`, `update`, `sort`, `take`, `skip`, `distinct`, `agg`, `join`, `each`, `flatten`, `transpose`, `get`, `split-col`, `parse` |
| Write | `write`, `tee`, `to-csv`, `to-json`, `to-ltsv` |
| Repeat | `watch` |

`open` picks the format from the file extension. When `where` or `agg` follows it directly, the file is filtered while it is read, and large files are read in chunks instead of being loaded whole.

### Names shared with installed commands

Some builtins share a name with a command you may have installed. A usage the builtin has gives a table, and any other usage runs the installed command with the arguments unchanged.

| You type | What runs |
|---|---|
| `ls -la`, `ps`, `open data.csv` | The builtin |
| `ls -lt`, `ps aux`, `df -T`, `watch -x date` | The installed command |
| `open .`, `open https://example.com`, `open report.pdf`, `open -a Safari` | The installed `open` |
| `join a.txt b.txt`, `rename foo bar *.txt` without a pipe before them | The installed command |

`command NAME` always runs the installed command. In a read-only block or a remote query, the usages above that need an installed command fail instead.

### Units

| Type | Written as |
|---|---|
| Size | `100MiB`, `1.5GB` |
| Duration | `500ms`, `2h` |
| Timestamp | `timestamp("2026-01-02T03:04:05Z")` |

Tables show units in a readable form. `--raw`, JSON and CSV keep the exact numbers.

### Read-only blocks and secrets

`sandbox --ro { ... }` runs a block that cannot write files, start external commands, signal processes or change jobs.

`secret set NAME VALUE` keeps a value out of the environment, the history and hooks. `http --secret` sends it without showing it.

### Remote nodes

A worker answers queries over mutual TLS 1.3, and signed leases limit what a client may run.

```sh
tbdsh init-ca --out ca
tbdsh issue-cert --ca-dir ca --name node1 --server --hosts 192.0.2.10 --out certs
tbdsh --worker --listen :9443 --node node1 --ca ca/ca.crt --cert certs/node1.crt --key certs/node1.key
```

`nodes add` registers a worker, and `@node1 ps | take 5` queries it. A lease restricts the commands of each stage, not what those commands run themselves, so give access only to people you trust.

## Interactive use

- Multi-line editing, bracketed paste, syntax colours, suggestions from history, undo and a kill ring. `repl-mode vi` switches to vi keys.
- `Ctrl-R` searches the history and can keep only successful commands, commands from this directory or slow ones. Several shells share one history file.
- `Tab` completes commands, flags, paths, column names, git refs, ssh hosts, and make, npm and just targets. Commands built with Cobra or Clap are asked for their own completions.
- `z NAME` jumps to a directory you use often.
- `hook add` runs a command on `chpwd`, `precmd`, `preexec` or `on-exit`.
- `env-apply` loads the environment printed by tools such as mise.

## Configuration

`~/.config/tbdsh/config.rsh` runs at the start of every interactive shell, and `login.rsh` before it in a login shell. `XDG_CONFIG_HOME` moves the directory.

| Variable | Effect |
|---|---|
| `TBDSH_EDIT_MODE=vi` | Start with vi keys |
| `TBDSH_HISTFILE` | History file; `HISTFILE` is used when this is not set |
| `TBDSH_OSC=0` | Do not send OSC 7 and OSC 133 to the terminal |
| `TBDSH_DYNAMIC_COMPLETE=0` | Do not ask other commands for completions |

`tbdsh --help` lists the command-line options.

## Development

```sh
make test    # all tests with the race detector
make lint    # golangci-lint
```

Packages depend on each other in one direction only, which `cmd/tbdsh/arch_layering_test.go` checks:

| Package | Holds |
|---|---|
| `internal/textwidth` | How many terminal columns a character takes |
| `internal/table` | Columns, units and table output |
| `internal/formats` | Readers for data formats |
| `internal/syntax` | Lexer, parser and syntax tree |
| `internal/sys` | Files, disks, processes, ports and terminals |
| `internal/net` | Certificates, leases and the worker protocol |
| `internal/repl` | Line editor and history |
| `internal/engine` | Sessions, execution, builtins and completion |
| `cmd/tbdsh` | Command line and interactive loop |

Code comments are not used unless a tool requires them or the intent cannot be expressed in the code.
