package engine

import (
	"context"
	"testing"
)

func TestSecretSet_NameAlreadyInEnvironmentVariablesAndTransactions_RemovesAllCopies(t *testing.T) {
	s, stdout, stderr := newCSVSession(t)
	s.SetEnv("MY_TOK", "old")
	s.mu.Lock()
	s.vars["MY_TOK"] = "varval"
	s.mu.Unlock()
	if _, code, err := s.EvalString(context.Background(), `env-apply '{"MY_TOK":"envval"}'`); err != nil || code != 0 {
		t.Fatalf("env-apply: code=%d err=%v", code, err)
	}
	if code := s.builtinSecret([]string{"set", "MY_TOK", "topsecret"}, stdout, stderr); code != 0 {
		t.Fatalf("secret set: %s", stderr.String())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.vars["MY_TOK"]; ok {
		t.Errorf("the shell variable remains")
	}
	if _, ok := s.env["MY_TOK"]; ok {
		t.Errorf("the environment variable remains")
	}
	for _, frame := range s.envTxStack {
		for _, entry := range frame.entries {
			if entry.key == "MY_TOK" {
				t.Errorf("a transaction still holds the old value")
			}
		}
	}
}
