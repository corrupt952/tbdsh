package engine

import (
	"bytes"
	"strings"
	"testing"
)

func TestSortLines_WithoutExternalSort_SortsStdinAndFiles(t *testing.T) {
	s := operatorSession(t, map[string]string{"a.txt": "b\na\n", "b.txt": "c\na"})
	for _, tc := range []struct {
		args  []string
		stdin string
		want  string
	}{
		{nil, "b\na\nb\n", "a\nb\nb\n"},
		{[]string{"-u"}, "b\na\nb\n", "a\nb\n"},
		{[]string{"-r", "-u"}, "b\na\nb\n", "b\na\n"},
		{[]string{"a.txt", "b.txt"}, "", "a\na\nb\nc\n"},
		{nil, "", ""},
	} {
		var out bytes.Buffer
		if err := s.sortLines(tc.args, strings.NewReader(tc.stdin), &out); err != nil || out.String() != tc.want {
			t.Errorf("sort %v: out=%q err=%v, want %q", tc.args, out.String(), err, tc.want)
		}
	}
}

func TestSortLines_UnknownFlagOrMissingFile_Fails(t *testing.T) {
	s := operatorSession(t, nil)
	var out bytes.Buffer
	for _, args := range [][]string{{"-n"}, {"missing.txt"}} {
		if err := s.sortLines(args, nil, &out); err == nil {
			t.Errorf("sort %v: no error", args)
		}
	}
}
