package engine

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"sort"
)

func runSort(ctx context.Context, s *Session, call builtinCall) builtinResult {
	if call.input != nil {
		return tableOrError(opSort(call.input, call.args))
	}
	if !s.isReadOnly() {
		if _, err := s.lookPath("sort"); err == nil {
			return runInstalledCommand(ctx, s, "sort", call.args, call)
		}
	}
	if err := s.sortLines(call.args, call.stdin, call.stdout); err != nil {
		return exitStatus(reportFailure(call.stderr, err))
	}
	return exitStatus(0)
}

func (s *Session) sortLines(args []string, stdin io.Reader, stdout io.Writer) error {
	reverse, unique := false, false
	flags := newFlagSet("sort")
	flags.toggle(&reverse, "-r", "--reverse")
	flags.toggle(&unique, "-u", "--unique")
	flags.onUnknown = func(flag string) error {
		return &unknownFlagError{command: "sort", flag: flag, note: "the external sort is unavailable here"}
	}
	files, err := flags.parse(args)
	if err != nil {
		return err
	}
	lines, err := s.readSortInput(files, stdin)
	if err != nil {
		return fmt.Errorf("sort: %w", err)
	}
	if reverse {
		sort.Sort(sort.Reverse(sort.StringSlice(lines)))
	} else {
		sort.Strings(lines)
	}
	for i, line := range lines {
		if unique && i > 0 && line == lines[i-1] {
			continue
		}
		fmt.Fprintln(stdout, line)
	}
	return nil
}

func (s *Session) readSortInput(files []string, stdin io.Reader) ([]string, error) {
	if len(files) == 0 {
		if stdin == nil {
			return nil, nil
		}
		return appendLines(nil, stdin)
	}
	var lines []string
	for _, name := range files {
		file, err := os.Open(s.resolvePath(name))
		if err != nil {
			return nil, err
		}
		lines, err = appendLines(lines, file)
		_ = file.Close()
		if err != nil {
			return nil, err
		}
	}
	return lines, nil
}

func appendLines(lines []string, r io.Reader) ([]string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4<<20)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines, scanner.Err()
}
