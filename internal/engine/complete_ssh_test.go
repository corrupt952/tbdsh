package engine

import "testing"

func TestSSHDirective_SpaceOrEqualsSeparator_SplitsKeyAndValue(t *testing.T) {
	for line, want := range map[string][2]string{
		"HostName a.example":     {"HostName", "a.example"},
		"HostName=a.example":     {"HostName", "a.example"},
		"HostName = a.example":   {"HostName", "a.example"},
		"HostName\ta.example":    {"HostName", "a.example"},
		`User "first last"`:      {"User", "first last"},
		"Include conf.d/* other": {"Include", "conf.d/* other"},
		"HostName":               {"", ""},
	} {
		if key, value := splitSSHDirective(line); key != want[0] || value != want[1] {
			t.Errorf("%q: got (%q, %q), want %q", line, key, value, want)
		}
	}
}
