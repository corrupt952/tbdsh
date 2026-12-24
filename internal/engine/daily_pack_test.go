package engine

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

func newTestDailySession(t *testing.T) *Session {
	t.Helper()
	var out, errBuf bytes.Buffer
	s := NewSession(Options{Stdout: &out, Stderr: &errBuf})
	s.mu.Lock()
	s.env["TBDSH_Z_FILE"] = ""
	s.mu.Unlock()
	return s
}

func TestDailySSHConfig(t *testing.T) {
	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	confD := filepath.Join(sshDir, "config.d")
	if err := os.MkdirAll(confD, 0o700); err != nil {
		t.Fatal(err)
	}

	mainCfg := strings.Join([]string{
		"Include " + filepath.Join(confD, "*.conf"),
		"",
		"Host prod prod-1 *.internal !bad",
		"  HostName 10.0.0.1",
		"  User deploy",
		"",
		"Host bastion",
		"  HostName bastion.example.com",
		"",
		"Host *",
		"  ServerAliveInterval 60",
	}, "\n")
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(mainCfg), 0o600); err != nil {
		t.Fatal(err)
	}

	extraCfg := strings.Join([]string{
		"Host staging-web",
		"  HostName staging.example.com",
		"  User ubuntu",
	}, "\n")
	if err := os.WriteFile(filepath.Join(confD, "10-staging.conf"), []byte(extraCfg), 0o600); err != nil {
		t.Fatal(err)
	}

	s := newTestDailySession(t)
	s.mu.Lock()
	s.env["HOME"] = home
	s.mu.Unlock()

	cands := s.completeDailyContext("ssh", nil, "")
	got := make(map[string]string, len(cands))
	for _, c := range cands {
		got[c.Value] = c.Hint
	}

	for _, forbidden := range []string{"*", "*.internal", "!bad"} {
		if _, ok := got[forbidden]; ok {
			t.Fatalf("unexpected wildcard/negated host alias %q in %v", forbidden, got)
		}
	}
	if got["staging-web"] != "ubuntu@staging.example.com" {
		t.Fatalf("staging-web hint = %q, want %q", got["staging-web"], "ubuntu@staging.example.com")
	}
	if got["prod"] != "deploy@10.0.0.1" {
		t.Fatalf("prod hint = %q, want %q", got["prod"], "deploy@10.0.0.1")
	}
	if got["prod-1"] != "deploy@10.0.0.1" {
		t.Fatalf("prod-1 hint = %q, want %q", got["prod-1"], "deploy@10.0.0.1")
	}
	if got["bastion"] != "bastion.example.com" {
		t.Fatalf("bastion hint = %q, want %q", got["bastion"], "bastion.example.com")
	}

	prefixed := s.completeDailyContext("scp", nil, "st")
	if len(prefixed) != 1 || prefixed[0].Value != "staging-web" {
		t.Fatalf("scp prefix 'st' = %+v, want [staging-web]", prefixed)
	}
	if rem := s.completeDailyContext("scp", nil, "staging-web:/etc/"); rem != nil {
		t.Fatalf("expected nil for remote scp path, got %+v", rem)
	}
}

func TestDailyMakefilePackageJustKill(t *testing.T) {
	dir := t.TempDir()

	makefile := strings.Join([]string{
		".PHONY: build test clean",
		"VAR := value",
		"build: dep",
		"\tgo build ./...",
		"test: build",
		"\tgo test ./...",
		"lint.ci:",
		"\tgolangci-lint run",
		".hidden:",
		"\techo nope",
	}, "\n")
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(makefile), 0o600); err != nil {
		t.Fatal(err)
	}

	longCmd := "NODE_ENV=production webpack --config webpack.prod.config.js --progress"
	pkgJSON := `{
  "name": "demo",
  "scripts": {
    "dev": "vite",
    "build": "` + longCmd + `"
  }
}`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkgJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	justfile := strings.Join([]string{
		"set shell := ['bash', '-cu']",
		"version := '1.0'",
		"# Comment",
		"@test-all args='':",
		"    cargo test {{args}}",
		"release:",
		"    cargo build --release",
	}, "\n")
	if err := os.WriteFile(filepath.Join(dir, "justfile"), []byte(justfile), 0o600); err != nil {
		t.Fatal(err)
	}

	s := newTestDailySession(t)
	s.mu.Lock()
	s.cwd = dir
	s.mu.Unlock()

	mk := s.completeDailyContext("make", nil, "")
	mkVals := make(map[string]bool)
	for _, c := range mk {
		mkVals[c.Value] = true
	}
	if !mkVals["build"] || !mkVals["test"] || !mkVals["lint.ci"] {
		t.Fatalf("missing expected make targets: %v", mkVals)
	}
	if mkVals[".PHONY"] || mkVals[".hidden"] || mkVals["VAR"] {
		t.Fatalf("unexpected make targets: %v", mkVals)
	}

	npmCands := s.completeDailyContext("npm", []string{"run"}, "")
	if len(npmCands) != 2 || npmCands[0].Value != "build" || npmCands[1].Value != "dev" {
		t.Fatalf("npm run = %+v", npmCands)
	}
	if len(npmCands[0].Hint) > 50 || !strings.HasSuffix(npmCands[0].Hint, "...") {
		t.Fatalf("expected truncated hint <= 50 chars, got len=%d %q", len(npmCands[0].Hint), npmCands[0].Hint)
	}
	if len(s.completeDailyContext("npm", nil, "")) != 0 {
		t.Fatalf("expected empty for bare npm")
	}
	if len(s.completeDailyContext("pnpm", []string{"run"}, "d")) != 1 {
		t.Fatalf("expected 1 match for pnpm run d")
	}
	if len(s.completeDailyContext("bun", []string{"run"}, "b")) != 1 {
		t.Fatalf("expected 1 match for bun run b")
	}
	if len(s.completeDailyContext("yarn", nil, "")) != 2 {
		t.Fatalf("expected 2 matches for bare yarn")
	}
	if len(s.completeDailyContext("yarn", []string{"run"}, "d")) != 1 {
		t.Fatalf("expected 1 match for yarn run d")
	}

	justCands := s.completeDailyContext("just", nil, "")
	justVals := make(map[string]bool)
	for _, c := range justCands {
		justVals[c.Value] = true
	}
	if !justVals["test-all"] || !justVals["release"] {
		t.Fatalf("missing expected just recipes: %v", justVals)
	}
	if justVals["set"] || justVals["version"] {
		t.Fatalf("unexpected just recipes: %v", justVals)
	}

	killCands := s.completeDailyContext("kill", nil, "")
	if runtime.GOOS == "linux" && len(killCands) == 0 {
		t.Fatalf("expected running PIDs on linux")
	}
}

func TestFromTableDockerPS(t *testing.T) {
	dockerPS := strings.Join([]string{
		"CONTAINER ID   IMAGE          COMMAND                  CREATED        STATUS       PORTS                  NAMES",
		"a1b2c3d4e5f6   nginx:latest   \"/docker-entrypoint.…\"   2 hours ago    Up 2 hours   0.0.0.0:80->80/tcp     web-proxy",
		"f6e5d4c3b2a1   redis:7        \"redis-server\"           5 days ago     Up 5 days    6379/tcp               cache",
	}, "\n")

	tbl, err := formats.ParseAlignedTable(nil, dockerPS, nil)
	if err != nil {
		t.Fatalf("opFromTable error: %v", err)
	}
	if tbl.RowCount() != 2 {
		t.Fatalf("rows = %d, want 2", tbl.RowCount())
	}
	if tbl.Cols[0].Name != "container_id" {
		t.Fatalf("col 0 = %q, want container_id", tbl.Cols[0].Name)
	}
	if tbl.Cols[6].Name != "names" {
		t.Fatalf("col 6 = %q, want names", tbl.Cols[6].Name)
	}
	if tbl.Cols[6].StrAt(0) != "web-proxy" || tbl.Cols[6].StrAt(1) != "cache" {
		t.Fatalf("unexpected names: %q, %q", tbl.Cols[6].StrAt(0), tbl.Cols[6].StrAt(1))
	}

	rawTbl, err := formats.ParseAlignedTable(nil, dockerPS, []string{"--raw-headers"})
	if err != nil {
		t.Fatalf("opFromTable --raw-headers error: %v", err)
	}
	if rawTbl.Cols[0].Name != "CONTAINER ID" {
		t.Fatalf("raw col 0 = %q, want %q", rawTbl.Cols[0].Name, "CONTAINER ID")
	}
}

func TestFromTableKubectlAndPSAndTypes(t *testing.T) {
	kubectlOut := strings.Join([]string{
		"NAME                     READY   STATUS    RESTARTS   MEM       CPU    ACTIVE",
		"api-7d4b8c9f-abcde       1/1     Running   0          128MiB    0.25   true",
		"worker-5c6d7e8f-12345    1/1     Running   3          2.5GB     1.50   false",
	}, "\n")

	tbl, err := formats.ParseAlignedTable(nil, kubectlOut, nil)
	if err != nil {
		t.Fatalf("opFromTable kubectl error: %v", err)
	}
	if tbl.RowCount() != 2 {
		t.Fatalf("rows = %d, want 2", tbl.RowCount())
	}
	if tbl.Cols[3].Type != table.ColI64 || tbl.Cols[3].I64[1] != 3 {
		t.Fatalf("restarts col = (%v, %v), want (i64, 3)", tbl.Cols[3].Type, tbl.Cols[3].I64)
	}
	if tbl.Cols[4].Type != table.ColI64 || tbl.Cols[4].Unit != table.UnitBytes {
		t.Fatalf("mem col = (%v, %v), want (i64, bytes)", tbl.Cols[4].Type, tbl.Cols[4].Unit)
	}
	if tbl.Cols[4].I64[0] != 128*1024*1024 {
		t.Fatalf("mem[0] = %d, want %d", tbl.Cols[4].I64[0], 128*1024*1024)
	}
	if tbl.Cols[5].Type != table.ColF64 || tbl.Cols[5].F64[1] != 1.5 {
		t.Fatalf("cpu col = (%v, %v), want (f64, 1.5)", tbl.Cols[5].Type, tbl.Cols[5].F64)
	}
	if tbl.Cols[6].Type != table.ColBool || !tbl.Cols[6].Bool[0] || tbl.Cols[6].Bool[1] {
		t.Fatalf("active col = (%v, %v), want (bool, [true false])", tbl.Cols[6].Type, tbl.Cols[6].Bool)
	}

	psOut := strings.Join([]string{
		"USER       PID  %CPU %MEM COMMAND",
		"root         1   0.1  0.2 /sbin/init splash",
		"alice     1234  12.5  3.4 /usr/bin/go test ./...",
	}, "\n")
	psTbl, err := formats.ParseAlignedTable(nil, psOut, nil)
	if err != nil {
		t.Fatalf("opFromTable ps aux error: %v", err)
	}
	if psTbl.RowCount() != 2 {
		t.Fatalf("ps rows = %d, want 2", psTbl.RowCount())
	}
	pidIdx := psTbl.FindCol("pid")
	if pidIdx < 0 || psTbl.Cols[pidIdx].Type != table.ColI64 || psTbl.Cols[pidIdx].I64[1] != 1234 {
		t.Fatalf("unexpected pid col: idx=%d", pidIdx)
	}
	cmdIdx := psTbl.FindCol("command")
	if cmdIdx < 0 || psTbl.Cols[cmdIdx].StrAt(1) != "/usr/bin/go test ./..." {
		t.Fatalf("unexpected command col value: %q", psTbl.Cols[cmdIdx].StrAt(1))
	}
}

func TestZFrecencyAndListAndJump(t *testing.T) {
	root := t.TempDir()
	apiDir := filepath.Join(root, "work", "api")
	apiDocsDir := filepath.Join(root, "work", "api", "docs")
	webDir := filepath.Join(root, "work", "web")
	for _, d := range []string{apiDir, apiDocsDir, webDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	zFile := filepath.Join(root, "z_dirs.json")
	var out, errBuf bytes.Buffer
	s := NewSession(Options{Stdout: &out, Stderr: &errBuf})
	s.mu.Lock()
	s.cwd = root
	s.env["HOME"] = root
	s.env["TBDSH_Z_FILE"] = zFile
	s.mu.Unlock()

	now := time.Now().Unix()
	seed := []zDirEntry{
		{Path: apiDir, Visits: 2, LastVisit: now - 300},
		{Path: apiDocsDir, Visits: 10, LastVisit: now - 60},
		{Path: webDir, Visits: 5, LastVisit: now - 10*86400},
	}
	if err := saveZEntriesAtomic(zFile, seed); err != nil {
		t.Fatal(err)
	}

	if st, err := os.Stat(zFile); err != nil {
		t.Fatal(err)
	} else if st.Mode().Perm() != 0o600 {
		t.Fatalf("zFile perm = %o, want 0600", st.Mode().Perm())
	}

	tbl, rc := s.builtinZ([]string{"-l", "api"}, &out, &errBuf)
	if rc != 0 || tbl == nil {
		t.Fatalf("z -l api failed: rc=%d stderr=%s", rc, errBuf.String())
	}
	if tbl.RowCount() != 2 {
		t.Fatalf("z -l api rows = %d, want 2", tbl.RowCount())
	}
	if tbl.Cols[0].Name != "score" || tbl.Cols[0].Type != table.ColF64 {
		t.Fatalf("col 0 = (%s, %v), want (score, f64)", tbl.Cols[0].Name, tbl.Cols[0].Type)
	}
	if tbl.Cols[1].Name != "visits" || tbl.Cols[1].Type != table.ColI64 {
		t.Fatalf("col 1 = (%s, %v), want (visits, i64)", tbl.Cols[1].Name, tbl.Cols[1].Type)
	}
	if tbl.Cols[2].StrAt(0) != apiDir {
		t.Fatalf("top match for 'api' = %q, want %q", tbl.Cols[2].StrAt(0), apiDir)
	}

	if _, rc := s.builtinZ([]string{"work", "web"}, &out, &errBuf); rc != 0 {
		t.Fatalf("z work web failed: rc=%d stderr=%s", rc, errBuf.String())
	}
	if s.Cwd() != webDir {
		t.Fatalf("cwd = %q, want %q", s.Cwd(), webDir)
	}

	if _, rc := s.builtinZ([]string{"-"}, &out, &errBuf); rc != 0 {
		t.Fatalf("z - failed: rc=%d stderr=%s", rc, errBuf.String())
	}
	if s.Cwd() != root {
		t.Fatalf("cwd after z - = %q, want %q", s.Cwd(), root)
	}

	s.mu.Lock()
	s.readOnlyDepth = 1
	s.mu.Unlock()
	beforeVisits, err := loadZEntries(zFile)
	if err != nil {
		t.Fatal(err)
	}
	var apiBefore int64
	for _, e := range beforeVisits {
		if e.Path == apiDir {
			apiBefore = e.Visits
		}
	}
	if _, rc := s.builtinZ([]string{"api"}, &out, &errBuf); rc != 0 {
		t.Fatalf("z api in ro mode failed: rc=%d", rc)
	}
	if s.Cwd() != apiDir {
		t.Fatalf("cwd in ro mode = %q, want %q", s.Cwd(), apiDir)
	}
	afterVisits, err := loadZEntries(zFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range afterVisits {
		if e.Path == apiDir && e.Visits != apiBefore {
			t.Fatalf("read-only mode persisted visit: before=%d after=%d", apiBefore, e.Visits)
		}
	}
}
