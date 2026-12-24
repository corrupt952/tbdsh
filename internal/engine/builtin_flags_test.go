package engine

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/corrupt952/tbdsh/internal/sys"
)

type sampleFlags struct {
	verbose  bool
	count    int
	name     string
	watching bool
	interval time.Duration
}

func parseSampleFlags(configure func(*flagSet), args ...string) (sampleFlags, []string, error) {
	var got sampleFlags
	flags := newFlagSet("sample")
	flags.toggle(&got.verbose, "-v", "--verbose")
	flags.integer(&got.count, 1, "-c", "--count")
	flags.text(&got.name, "--name")
	flags.watch(&got.watching, &got.interval)
	if configure != nil {
		configure(flags)
	}
	operands, err := flags.parse(args)
	return got, operands, err
}

func TestFlagSet_ValueForms_AreEquivalent(t *testing.T) {
	want := sampleFlags{verbose: true, count: 3, name: "x"}
	for _, args := range [][]string{
		{"-v", "-c", "3", "--name", "x", "file"},
		{"--verbose", "--count=3", "--name=x", "file"},
		{"file", "--count", "3", "-v", "--name=x"},
	} {
		got, operands, err := parseSampleFlags(nil, args...)
		if err != nil || got != want || !reflect.DeepEqual(operands, []string{"file"}) {
			t.Errorf("%q: flags=%+v operands=%q err=%v", args, got, operands, err)
		}
	}
}

func TestFlagSet_InvalidInput_Fails(t *testing.T) {
	for _, args := range [][]string{{"--count"}, {"--count", "x"}, {"--count=0"}, {"--verbose=1"}, {"--nope"}, {"-vx"}, {"--watch=soon"}} {
		if got, _, err := parseSampleFlags(nil, args...); err == nil {
			t.Errorf("%q: accepted as %+v", args, got)
		}
	}
}

func TestFlagSet_WatchInterval_IsOptional(t *testing.T) {
	cases := []struct {
		args     []string
		interval time.Duration
		operands []string
	}{
		{[]string{"--watch"}, defaultWatchInterval, nil},
		{[]string{"--watch", "50ms", "rest"}, 50 * time.Millisecond, []string{"rest"}},
		{[]string{"-w", "rest"}, defaultWatchInterval, []string{"rest"}},
		{[]string{"--watch=2s"}, 2 * time.Second, nil},
	}
	for _, tc := range cases {
		got, operands, err := parseSampleFlags(nil, tc.args...)
		if err != nil || !got.watching || got.interval != tc.interval || !reflect.DeepEqual(operands, tc.operands) {
			t.Errorf("%q: flags=%+v operands=%q err=%v", tc.args, got, operands, err)
		}
	}
}

func TestFlagSet_StopAtOperand_LeavesLaterFlagsAlone(t *testing.T) {
	stop := func(flags *flagSet) { flags.stopAtOperand = true }
	got, operands, err := parseSampleFlags(stop, "-v", "cmd", "--count", "x")
	if err != nil || !got.verbose || !reflect.DeepEqual(operands, []string{"cmd", "--count", "x"}) {
		t.Errorf("flags=%+v operands=%q err=%v", got, operands, err)
	}
	_, operands, err = parseSampleFlags(nil, "--", "-v")
	if err != nil || !reflect.DeepEqual(operands, []string{"-v"}) {
		t.Errorf("after --: operands=%q err=%v", operands, err)
	}
}

func TestFlagSet_Cluster_AppliesEveryLetter(t *testing.T) {
	quiet := false
	addQuiet := func(flags *flagSet) { flags.toggle(&quiet, "-q") }
	got, _, err := parseSampleFlags(addQuiet, "-vq")
	if err != nil || !got.verbose || !quiet {
		t.Errorf("-vq: verbose=%v quiet=%v err=%v", got.verbose, quiet, err)
	}
	got, operands, err := parseSampleFlags(addQuiet, "-qvc", "4", "file")
	if err != nil || got.count != 4 || !reflect.DeepEqual(operands, []string{"file"}) {
		t.Errorf("-qvc 4: flags=%+v operands=%q err=%v", got, operands, err)
	}
	for _, args := range [][]string{{"-vz"}, {"-cv", "4"}, {"-vc"}} {
		if got, _, err := parseSampleFlags(addQuiet, args...); err == nil {
			t.Errorf("%q: accepted as %+v", args, got)
		}
	}
}

func TestBuiltinRegistry_UnknownFlag_ExitsTwoNamingTheFlag(t *testing.T) {
	const flag = "--no-such-flag"
	input := lsSchema.build([]sys.FileEntry{{Name: "a"}})
	for _, spec := range builtins.specs {
		if spec.flags.style == rawArguments {
			continue
		}
		for _, name := range spec.names() {
			var stdout, stderr bytes.Buffer
			s := newLineSession(t.TempDir(), &stdout, &stderr)
			_, code, _, err := s.execBuiltin(context.Background(), name, []string{flag}, input, strings.NewReader(""), &stdout, &stderr)
			run := lineRun{stderr: stderr.String(), code: code, err: err}
			if message := run.message(); code != 2 || !strings.Contains(message, flag) {
				t.Errorf("%s: code=%d message=%q, want code 2 naming the flag", name, code, message)
			}
		}
	}
}
