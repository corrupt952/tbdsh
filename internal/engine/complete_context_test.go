package engine

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCompleteVariables_PartialName_ListsVariablesWithoutSecrets(t *testing.T) {
	s := completionSession(t, t.TempDir())
	s.SetEnv("ZZ_ENV", "1")
	execAll(t, s, "ZZ_VAR=2")
	s.storeSecret("ZZ_SECRET", "x")
	want := []string{"$ZZ_ENV", "$ZZ_VAR"}
	if got := completeAtEnd(s, "echo $ZZ_"); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCompleteColumns_QuotedCSVHeader_KeepsCommasInsideNames(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "p.csv", "name,\"last, first\",age\nx,y,1\n")
	s := completionSession(t, dir)
	want := []string{"name", "last, first", "age"}
	if got := completeAtEnd(s, "open p.csv | select "); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func gitWorktree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	common := filepath.Join(root, "repo", ".git")
	linked := filepath.Join(common, "worktrees", "topic")
	work := filepath.Join(root, "topic")
	for _, dir := range []string{filepath.Join(common, "refs", "heads"), linked, work} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFixture(t, filepath.Join(common, "refs", "heads"), "main", "0\n")
	writeFixture(t, common, "packed-refs", "# pack-refs\n1111111 refs/heads/packed\n2222222 refs/tags/v1\n^3333333\n")
	writeFixture(t, linked, "commondir", "../..\n")
	writeFixture(t, work, ".git", "gitdir: "+linked+"\n")
	return work
}

func TestCompleteGit_InALinkedWorktree_ListsSharedRefs(t *testing.T) {
	s := completionSession(t, gitWorktree(t))
	want := []string{"main", "packed", "v1"}
	if got := completeAtEnd(s, "git checkout "); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCompleteGit_BranchDelete_OffersBranches(t *testing.T) {
	s := completionSession(t, gitWorktree(t))
	if got, want := completeAtEnd(s, "git branch -d p"), []string{"packed"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCompleteSSH_TrailingCommentAndHomeInclude_ReadsTheSessionHome(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(home, ".ssh"), "config", "Include ~/extra\nHost web db # production\n  User admin\n")
	writeFixture(t, home, "extra", "Host \"jump\"\n  HostName 10.0.0.1\n")
	s := completionSession(t, t.TempDir())
	s.SetEnv("HOME", home)
	want := []string{"jump", "web", "db"}
	if got := completeAtEnd(s, "ssh "); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCompleteMake_TargetsInSubdirectories_AreOffered(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "Makefile", "bin/app: main.go\n\tgo build\nCFLAGS := -O2\nclean:\n")
	s := completionSession(t, dir)
	want := []string{"bin/app", "clean"}
	if got := completeAtEnd(s, "make "); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCompleteProjectFiles_BrokenPackageJSON_FallsBackToPaths(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "package.json", "{broken")
	s := completionSession(t, dir)
	if got, want := completeAtEnd(s, "npm run "), []string{"package.json"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCompleteFlags_Builtin_DoesNotAskAnInstalledCommandOfTheSameName(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ls"), []byte("#!/bin/sh\necho '  --from-the-system  x'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := completionSession(t, t.TempDir())
	s.SetEnv("PATH", bin)
	if got := completeAtEnd(s, "ls --"); len(got) != 0 {
		t.Fatalf("got %q, want nothing", got)
	}
}
