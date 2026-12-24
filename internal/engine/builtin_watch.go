package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/corrupt952/tbdsh/internal/table"
)

const (
	defaultWatchInterval = time.Second
	minWatchInterval     = 10 * time.Millisecond
)

var watchBuiltins = []builtinSpec{
	{
		name:     "watch",
		category: categorySource,
		summary:  "rerun a pipeline at an interval",
		readOnly: readOnlyAllowed,
		flags:    parsesFlags,
		completions: hintedValues{
			{"-n", "refresh interval (e.g. 500ms, 2s)"},
			{"--interval", "refresh interval"},
			{"--diff", "highlight changed lines"},
			{"--count", "stop after N frames"},
		},
		installed: whenUnsupported(parses(parseWatchArgs)),
		run: func(ctx context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinWatch(ctx, call.args, call.stdout, call.stderr))
		},
	},
}

type frameSchedule struct {
	interval time.Duration
	count    int
}

func (f frameSchedule) run(ctx context.Context, draw func(frame int) (code int, again bool)) int {
	for frame := 1; ctx.Err() == nil; frame++ {
		if code, again := draw(frame); !again {
			return code
		}
		if f.count > 0 && frame >= f.count {
			return 0
		}
		if !waitInterval(ctx, f.interval) {
			return 0
		}
	}
	return 0
}

func (f frameSchedule) redrawsTerminal(stdout io.Writer) bool {
	return f.count == 0 && isWriterTTY(stdout)
}

func (f frameSchedule) writeHeader(buf *bytes.Buffer, label string, frame int, redraw bool) {
	stamp := time.Now().Format(time.RFC3339)
	if redraw {
		fmt.Fprintf(buf, "\x1b[H\x1b[JEvery %s: %s  %s\n\n", f.interval, label, stamp)
	} else {
		fmt.Fprintf(buf, "--- Every %s: %s  %s [frame %d] ---\n", f.interval, label, stamp, frame)
	}
}

func waitInterval(ctx context.Context, interval time.Duration) bool {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func isWriterTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func (f *flagSet) watch(watching *bool, interval *time.Duration) {
	parse := func(raw string) (time.Duration, bool) {
		d, err := time.ParseDuration(raw)
		return d, err == nil && d > 0
	}
	f.handle(flagHandler{
		acceptsNext: func(next string) bool {
			_, ok := parse(next)
			return ok
		},
		apply: func(raw string) error {
			*watching = true
			if raw == "" {
				*interval = defaultWatchInterval
				return nil
			}
			d, ok := parse(raw)
			if !ok {
				return fmt.Errorf("%s: invalid --watch interval %q", f.command, raw)
			}
			*interval = d
			return nil
		},
	}, []string{"-w", "--watch"})
}

func (s *Session) watchTable(ctx context.Context, label string, schedule frameSchedule, stdout, stderr io.Writer, fetch func(context.Context) (*table.Table, error)) int {
	redraw := schedule.redrawsTerminal(stdout)
	return schedule.run(ctx, func(frame int) (int, bool) {
		var buf bytes.Buffer
		tbl, err := fetch(ctx)
		if err == nil {
			schedule.writeHeader(&buf, label, frame, redraw)
			err = tbl.PrintFormatted(&buf, s.opts.MaxRows, s.opts.Format, redraw, s.opts.RawUnits)
		}
		if ctx.Err() != nil {
			return 0, false
		}
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", label, err)
			return 1, false
		}
		_, err = stdout.Write(buf.Bytes())
		return 0, err == nil
	})
}

type watchRequest struct {
	schedule   frameSchedule
	diff       bool
	stream     bool
	diffEvents bool
	keyColumn  string
	pipeline   string
}

func parseWatchArgs(args []string) (watchRequest, error) {
	req := watchRequest{schedule: frameSchedule{interval: defaultWatchInterval}}
	flags := newFlagSet("watch")
	flags.stopAtOperand = true
	flags.duration(&req.schedule.interval, minWatchInterval, "-n", "--interval")
	flags.integer(&req.schedule.count, 1, "--count")
	flags.toggle(&req.diff, "-d", "--diff")
	flags.toggle(&req.stream, "--stream")
	flags.toggle(&req.diffEvents, "--diff-events")
	flags.text(&req.keyColumn, "--key")
	words, err := flags.parse(args)
	if err != nil {
		return req, err
	}
	if len(words) == 0 {
		return req, errors.New("watch: usage: watch [-n 1s] [--count N] [--diff] [--stream] [--diff-events [--key col]] <pipeline...>")
	}
	switch {
	case req.diff && (req.stream || req.diffEvents):
		return req, errors.New("watch: --diff cannot be used with --stream or --diff-events")
	case req.keyColumn != "" && !req.diffEvents:
		return req, errors.New("watch: --key requires --diff-events")
	}
	if req.pipeline = normalizeWatchCmd(words); req.pipeline == "" {
		return req, errors.New("watch: empty pipeline")
	}
	return req, nil
}

func normalizeWatchCmd(words []string) string {
	joined := strings.TrimSpace(strings.Join(words, " "))
	if len(joined) >= 2 && joined[0] == '{' && closingBrace(joined) == len(joined)-1 {
		return strings.TrimSpace(joined[1 : len(joined)-1])
	}
	return joined
}

func closingBrace(src string) int {
	depth := 0
	inSingle, inDouble, escaped := false, false, false
	for i := 0; i < len(src); i++ {
		ch := src[i]
		switch {
		case escaped:
			escaped = false
		case ch == '\\' && !inSingle:
			escaped = true
		case ch == '\'' && !inDouble:
			inSingle = !inSingle
		case ch == '"' && !inSingle:
			inDouble = !inDouble
		case inSingle || inDouble:
		case ch == '{':
			depth++
		case ch == '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func (s *Session) builtinWatch(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	req, err := parseWatchArgs(args)
	if err != nil {
		return reportFailure(stderr, err)
	}
	if req.stream || req.diffEvents {
		return s.streamWatchEvents(ctx, req, stdout, stderr)
	}
	return s.redrawWatch(ctx, req, stdout)
}

func (s *Session) runWatched(ctx context.Context, pipeline string, stdout, stderr io.Writer) outcome {
	defer s.suspendControlFlow()()
	return s.evalScript(ctx, pipeline, stdio{in: s.opts.Stdin, out: stdout, err: stderr})
}

func (s *Session) redrawWatch(ctx context.Context, req watchRequest, stdout io.Writer) int {
	redraw := req.schedule.redrawsTerminal(stdout)
	var prevLines []string
	return req.schedule.run(ctx, func(frame int) (int, bool) {
		var out, errOut bytes.Buffer
		res := s.runWatched(ctx, req.pipeline, &out, &errOut)
		err := res.err
		if res.hasUnprintedTable() {
			err = res.table.PrintFormatted(&out, s.opts.MaxRows, s.opts.Format, redraw, s.opts.RawUnits)
		}

		body := out.String()
		lines := splitLinesKeepNoTrailingEmpty(body)
		if req.diff && prevLines != nil {
			body = formatWatchDiff(prevLines, lines, redraw)
		}
		prevLines = lines

		var buf bytes.Buffer
		req.schedule.writeHeader(&buf, req.pipeline, frame, redraw)
		buf.WriteString(body)
		if body != "" && !strings.HasSuffix(body, "\n") {
			buf.WriteByte('\n')
		}
		if ctx.Err() == nil {
			if err != nil {
				fmt.Fprintf(&buf, "error: %v\n", err)
			} else {
				buf.Write(errOut.Bytes())
			}
		}
		_, err = stdout.Write(buf.Bytes())
		return 0, err == nil && !s.isLeaving()
	})
}

func splitLinesKeepNoTrailingEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

func formatWatchDiff(prev, cur []string, tty bool) string {
	prefix, suffix := "* ", "\n"
	if tty {
		prefix, suffix = "\x1b[7m", "\x1b[0m\n"
	}
	var b strings.Builder
	for i, line := range cur {
		if i < len(prev) && prev[i] == line {
			b.WriteString(line + "\n")
		} else {
			b.WriteString(prefix + line + suffix)
		}
	}
	return b.String()
}
