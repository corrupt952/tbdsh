package net

import (
	"testing"
	"time"
)

func TestVerifyLease_RestrictedOps_ComparesCommandName(t *testing.T) {
	caDir, caPEM, _, _ := setupTestPKI(t)
	restricted, err := IssueLease(caDir, "alice", "node-1", []string{"where", "select"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	any, err := IssueLease(caDir, "alice", "node-1", []string{"*"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name  string
		token string
		ops   []string
		ok    bool
	}{
		{"stage with arguments", restricted, []string{"where status == 500"}, true},
		{"several stages", restricted, []string{"where status == 500", "select path"}, true},
		{"surrounding whitespace", restricted, []string{" \n\t where\tstatus == 500"}, true},
		{"newline separator", restricted, []string{"where\nstatus == 500"}, true},
		{"carriage return separator", restricted, []string{"where\r\nstatus == 500"}, true},
		{"one stage not allowed", restricted, []string{"where a == 1", "rm -rf x"}, false},
		{"allowed name as argument", restricted, []string{"rm where"}, false},
		{"allowed name as prefix", restricted, []string{"wherever x"}, false},
		{"joined with separator", restricted, []string{"where;rm x"}, false},
		{"non-breaking space is part of the name", restricted, []string{"where\u00a0x"}, false},
		{"blank stage", restricted, []string{"  "}, false},
		{"wildcard", any, []string{"rm -rf x", ""}, true},
	}
	for _, tc := range cases {
		err := VerifyLease(caPEM, tc.token, "node-1", tc.ops)
		if (err == nil) != tc.ok {
			t.Errorf("%s: VerifyLease(%q) = %v, want ok=%v", tc.name, tc.ops, err, tc.ok)
		}
	}
}
