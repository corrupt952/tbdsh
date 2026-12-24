package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArithLiteralsAndPrecedence(t *testing.T) {
	cases := []struct {
		expr string
		want int64
	}{
		{"", 0},
		{"   ", 0},
		{"42", 42},
		{"0x1f", 31},
		{"0X10 + 010", 24},
		{"077", 63},
		{"1 + 2 * 3", 7},
		{"(1 + 2) * 3", 9},
		{"20 / 3", 6},
		{"20 % 3", 2},
		{"-5 + +3", -2},
		{"!0", 1},
		{"!5", 0},
		{"~0", -1},
		{"1 << 4", 16},
		{"32 >> 2", 8},
		{"3 < 4", 1},
		{"4 <= 4", 1},
		{"5 > 6", 0},
		{"5 >= 5", 1},
		{"7 == 7", 1},
		{"7 != 8", 1},
		{"6 & 3", 2},
		{"6 ^ 3", 5},
		{"6 | 3", 7},
		{"1 && 2", 1},
		{"1 && 0", 0},
		{"0 || 3", 1},
		{"0 || 0", 0},
		{"1 ? 10 : 20", 10},
		{"0 ? 10 : 20", 20},
		{"1, 2, 3 + 4", 7},
	}
	for _, tc := range cases {
		got, err := evalArith(tc.expr, nil, nil)
		if err != nil {
			t.Errorf("evalArith(%q) unexpected error: %v", tc.expr, err)
			continue
		}
		if got != tc.want {
			t.Errorf("evalArith(%q) = %d, want %d", tc.expr, got, tc.want)
		}
	}
}

func TestArithVarsAssignAndIncDec(t *testing.T) {
	vars := map[string]string{"x": "5", "y": "3"}
	get := func(k string) string { return vars[k] }
	set := func(k, v string) { vars[k] = v }

	if got, err := evalArith("x + $y + unsetVar", get, set); err != nil || got != 8 {
		t.Fatalf("x + $y + unsetVar = %d, %v; want 8, nil", got, err)
	}
	if got, err := evalArith("x += 10", get, set); err != nil || got != 15 || vars["x"] != "15" {
		t.Fatalf("x += 10 = %d, %v, vars[x]=%q; want 15, nil, \"15\"", got, err, vars["x"])
	}
	if got, err := evalArith("x -= 3", get, set); err != nil || got != 12 {
		t.Fatalf("x -= 3 = %d, %v; want 12, nil", got, err)
	}
	if got, err := evalArith("x *= 2", get, set); err != nil || got != 24 {
		t.Fatalf("x *= 2 = %d, %v; want 24, nil", got, err)
	}
	if got, err := evalArith("x /= 4", get, set); err != nil || got != 6 {
		t.Fatalf("x /= 4 = %d, %v; want 6, nil", got, err)
	}
	if got, err := evalArith("x %= 4", get, set); err != nil || got != 2 {
		t.Fatalf("x %%= 4 = %d, %v; want 2, nil", got, err)
	}
	if got, err := evalArith("++x", get, set); err != nil || got != 3 || vars["x"] != "3" {
		t.Fatalf("++x = %d, %v, vars[x]=%q; want 3, nil, \"3\"", got, err, vars["x"])
	}
	if got, err := evalArith("x++", get, set); err != nil || got != 3 || vars["x"] != "4" {
		t.Fatalf("x++ = %d, %v, vars[x]=%q; want 3, nil, \"4\"", got, err, vars["x"])
	}
	if got, err := evalArith("--x", get, set); err != nil || got != 3 || vars["x"] != "3" {
		t.Fatalf("--x = %d, %v, vars[x]=%q; want 3, nil, \"3\"", got, err, vars["x"])
	}
	if got, err := evalArith("x--", get, set); err != nil || got != 3 || vars["x"] != "2" {
		t.Fatalf("x-- = %d, %v, vars[x]=%q; want 3, nil, \"2\"", got, err, vars["x"])
	}
	if got, err := evalArith("z = 7", get, set); err != nil || got != 7 || vars["z"] != "7" {
		t.Fatalf("z = 7 = %d, %v, vars[z]=%q; want 7, nil, \"7\"", got, err, vars["z"])
	}

	if got, err := evalArith("0 && (1 / 0)", get, set); err != nil || got != 0 {
		t.Fatalf("0 && (1 / 0) = %d, %v; want 0, nil", got, err)
	}
	if got, err := evalArith("1 || (z = 99)", get, set); err != nil || got != 1 || vars["z"] != "7" {
		t.Fatalf("1 || (z = 99) = %d, %v, vars[z]=%q; want 1, nil, \"7\"", got, err, vars["z"])
	}
	if got, err := evalArith("1 ? 42 : (1 / 0)", get, set); err != nil || got != 42 {
		t.Fatalf("1 ? 42 : (1 / 0) = %d, %v; want 42, nil", got, err)
	}
}

func TestArithErrorsAndDepthLimit(t *testing.T) {
	if _, err := evalArith("10 / 0", nil, nil); err == nil {
		t.Error("expected division by zero error")
	}
	if _, err := evalArith("10 % 0", nil, nil); err == nil {
		t.Error("expected modulo by zero error")
	}
	vars := map[string]string{"x": "5"}
	if _, err := evalArith("x /= 0", func(k string) string { return vars[k] }, func(k, v string) { vars[k] = v }); err == nil {
		t.Error("expected division by zero error for /=")
	}
	deep := strings.Repeat("(", maxArithDepth+5) + "1" + strings.Repeat(")", maxArithDepth+5)
	if _, err := evalArith(deep, nil, nil); err == nil || !strings.Contains(err.Error(), "depth") {
		t.Errorf("expected depth limit error, got %v", err)
	}
}

func TestParamExpAllOperators(t *testing.T) {
	vars := map[string]string{
		"EMPTY": "",
		"NAME":  "alice",
		"UTF8":  "こんにちは",
		"FILE":  "archive.tar.gz",
		"PATH":  "/usr/local/bin/go",
		"FOO":   "foo1foo2foo3",
		"MIXED": "Hello World",
		"OTHER": "fallback",
	}
	lookup := func(k string) (string, bool) { v, ok := vars[k]; return v, ok }
	assign := func(k, v string) { vars[k] = v }
	expand := func(s string) string {
		if s == "$OTHER" {
			return vars["OTHER"]
		}
		return s
	}

	cases := []struct {
		expr string
		want string
	}{
		{"NAME", "alice"},
		{"UNSET", ""},
		{"#NAME", "5"},
		{"#UTF8", "5"},
		{"#UNSET", "0"},
		{"UNSET:-def", "def"},
		{"EMPTY:-def", "def"},
		{"NAME:-def", "alice"},
		{"UNSET-def", "def"},
		{"EMPTY-def", ""},
		{"UNSET:-$OTHER", "fallback"},
		{"NAME:+alt", "alt"},
		{"EMPTY:+alt", ""},
		{"UNSET:+alt", ""},
		{"EMPTY+alt", "alt"},
		{"UNSET+alt", ""},
		{"FILE#*.}", "archive.tar.gz"},
		{"FILE#*.t", "ar.gz"},
		{"PATH#*/", "usr/local/bin/go"},
		{"PATH##*/", "go"},
		{"FILE%.*", "archive.tar"},
		{"FILE%%.*", "archive"},
		{"FOO/foo/bar", "bar1foo2foo3"},
		{"FOO//foo/bar", "bar1bar2bar3"},
		{"FOO//foo", "123"},
		{"NAME:1", "lice"},
		{"NAME:1:3", "lic"},
		{"NAME: -3", "ice"},
		{"UTF8:1:2", "んに"},
		{"UTF8: -2", "ちは"},
		{"NAME^", "Alice"},
		{"NAME^^", "ALICE"},
		{"MIXED,", "hello World"},
		{"MIXED,,", "hello world"},
		{"${PATH##*/}", "go"},
	}
	for _, tc := range cases {
		got, err := evalParamExp(tc.expr, lookup, assign, expand)
		if err != nil {
			t.Errorf("evalParamExp(%q) unexpected error: %v", tc.expr, err)
			continue
		}
		if got != tc.want {
			t.Errorf("evalParamExp(%q) = %q, want %q", tc.expr, got, tc.want)
		}
	}

	if got, err := evalParamExp("NEWVAR:=created", lookup, assign, expand); err != nil || got != "created" || vars["NEWVAR"] != "created" {
		t.Fatalf("NEWVAR:=created = %q, %v, stored=%q", got, err, vars["NEWVAR"])
	}
	if got, err := evalParamExp("EMPTY:=filled", lookup, assign, expand); err != nil || got != "filled" || vars["EMPTY"] != "filled" {
		t.Fatalf("EMPTY:=filled = %q, %v, stored=%q", got, err, vars["EMPTY"])
	}
	if got, err := evalParamExp("UNSET2=val2", lookup, assign, expand); err != nil || got != "val2" || vars["UNSET2"] != "val2" {
		t.Fatalf("UNSET2=val2 = %q, %v, stored=%q", got, err, vars["UNSET2"])
	}

	if _, err := evalParamExp("MISSING:?is required", lookup, assign, expand); err == nil || !strings.Contains(err.Error(), "is required") {
		t.Errorf("expected error for MISSING:?is required, got %v", err)
	}
	vars["EMPTY2"] = ""
	if _, err := evalParamExp("EMPTY2:?empty msg", lookup, assign, expand); err == nil || !strings.Contains(err.Error(), "empty msg") {
		t.Errorf("expected error for EMPTY2:?empty msg, got %v", err)
	}
	if got, err := evalParamExp("EMPTY2?unset only", lookup, assign, expand); err != nil || got != "" {
		t.Errorf("EMPTY2?unset only = %q, %v; want \"\", nil", got, err)
	}
}

func TestDoubleBracketExpressions(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(filePath, []byte("hi"), 0o755); err != nil {
		t.Fatal(err)
	}
	emptyPath := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(emptyPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(dir, "hello.link")
	if err := os.Symlink(filePath, linkPath); err != nil {
		t.Fatal(err)
	}

	resolve := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(dir, p)
	}

	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"]]"}, false},
		{[]string{"nonempty", "]]"}, true},
		{[]string{"", "]]"}, false},
		{[]string{"-z", "", "]]"}, true},
		{[]string{"-z", "abc", "]]"}, false},
		{[]string{"-n", "abc", "]]"}, true},
		{[]string{"-n", "", "]]"}, false},
		{[]string{"report.txt", "==", "*.txt", "]]"}, true},
		{[]string{"report.csv", "=", "*.txt", "]]"}, false},
		{[]string{"report.csv", "!=", "*.txt", "]]"}, true},
		{[]string{"abc123", "=~", `^[a-z]+[0-9]+$`, "]]"}, true},
		{[]string{"abc", "=~", `[0-9]+`, "]]"}, false},
		{[]string{"apple", "<", "banana", "]]"}, true},
		{[]string{"banana", ">", "apple", "]]"}, true},
		{[]string{"10", "-eq", "10", "]]"}, true},
		{[]string{"10", "-ne", "20", "]]"}, true},
		{[]string{"5", "-lt", "10", "]]"}, true},
		{[]string{"10", "-le", "10", "]]"}, true},
		{[]string{"15", "-gt", "10", "]]"}, true},
		{[]string{"10", "-ge", "10", "]]"}, true},
		{[]string{"!", "1", "-eq", "2", "]]"}, true},
		{[]string{"(", "a", "==", "b", "||", "c", "==", "c", ")", "&&", "1", "-lt", "2", "]]"}, true},
		{[]string{"-e", "hello.txt", "]]"}, true},
		{[]string{"-e", "missing.txt", "]]"}, false},
		{[]string{"-f", "hello.txt", "]]"}, true},
		{[]string{"-f", dir, "]]"}, false},
		{[]string{"-d", dir, "]]"}, true},
		{[]string{"-d", "hello.txt", "]]"}, false},
		{[]string{"-L", "hello.link", "]]"}, true},
		{[]string{"-h", "hello.link", "]]"}, true},
		{[]string{"-L", "hello.txt", "]]"}, false},
		{[]string{"-r", "hello.txt", "]]"}, true},
		{[]string{"-w", "hello.txt", "]]"}, true},
		{[]string{"-x", "hello.txt", "]]"}, true},
		{[]string{"-s", "hello.txt", "]]"}, true},
		{[]string{"-s", "empty.txt", "]]"}, false},
	}
	for _, tc := range cases {
		got, err := evalDoubleBracket(tc.args, resolve)
		if err != nil {
			t.Errorf("evalDoubleBracket(%v) unexpected error: %v", tc.args, err)
			continue
		}
		if got != tc.want {
			t.Errorf("evalDoubleBracket(%v) = %v, want %v", tc.args, got, tc.want)
		}
	}

	if _, err := evalDoubleBracket([]string{"a", "==", "a"}, resolve); err == nil {
		t.Error("expected error when closing ']]' is missing")
	}
	if _, err := evalDoubleBracket([]string{"abc", "=~", "[unclosed", "]]"}, resolve); err == nil {
		t.Error("expected error for invalid regexp")
	}
}

func TestArith_CyclicVariableOrMinInt64Division_Fails(t *testing.T) {
	vars := map[string]string{"a": "b", "b": "a"}
	get := func(k string) string { return vars[k] }
	set := func(k, v string) { vars[k] = v }

	if _, err := evalArith("a", get, set); err == nil {
		t.Fatalf("expected depth error on cyclic var reference a->b->a, got nil")
	}
	if _, err := evalArith("-9223372036854775808 / -1", get, set); err == nil {
		t.Fatalf("expected overflow error on MinInt64 / -1, got nil")
	}
	if _, err := evalArith("-9223372036854775808 % -1", get, set); err == nil {
		t.Fatalf("expected overflow error on MinInt64 %% -1, got nil")
	}
}

func TestParamExp_MultibyteTextOrHugeLength_CutsBetweenCharacters(t *testing.T) {
	vars := map[string]string{"s": "あいうえお", "p": "東京/大阪/京都"}
	get := func(k string) (string, bool) { v, ok := vars[k]; return v, ok }
	set := func(k, v string) { vars[k] = v }
	exp := func(s string) string { return s }

	got, err := evalParamExp("s:1:9223372036854775807", get, set, exp)
	if err != nil || got != "いうえお" {
		t.Fatalf("huge substring length: got (%q, %v), want (%q, nil)", got, err, "いうえお")
	}
	got, err = evalParamExp("p#東京/", get, set, exp)
	if err != nil || got != "大阪/京都" {
		t.Fatalf("UTF-8 prefix strip: got (%q, %v), want (%q, nil)", got, err, "大阪/京都")
	}
	got, err = evalParamExp("p/大阪/名古屋", get, set, exp)
	if err != nil || got != "東京/名古屋/京都" {
		t.Fatalf("UTF-8 replace: got (%q, %v), want (%q, nil)", got, err, "東京/名古屋/京都")
	}
}

func TestDoubleBracket_UnaryOperatorAsLeftOperand_IsComparedAsText(t *testing.T) {
	ok, err := evalDoubleBracket([]string{"-n", "==", "-n", "]]"}, nil)
	if err != nil || !ok {
		t.Fatalf("[[ -n == -n ]]: got (%v, %v), want (true, nil)", ok, err)
	}
	ok, err = evalDoubleBracket([]string{"-f", "!=", "-d", "]]"}, nil)
	if err != nil || !ok {
		t.Fatalf("[[ -f != -d ]]: got (%v, %v), want (true, nil)", ok, err)
	}
}
