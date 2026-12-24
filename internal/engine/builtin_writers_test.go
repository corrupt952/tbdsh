package engine

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWriters_TableToFile_FollowsExtension(t *testing.T) {
	for name, want := range map[string]string{
		"out.csv":    "k,v\na,1\n",
		"out.tsv":    "k\tv\na\t1\n",
		"out.ltsv":   "k:a\tv:1\n",
		"out.txt":    "k,v\na,1\n",
		"out.JSON":   "",
		"out.ndjson": "",
		"out.md":     "",
	} {
		dir := t.TempDir()
		writeFixture(t, dir, "in.csv", "k,v\na,1\n")
		written := make(map[string]string)
		for _, command := range []string{"write", "tee"} {
			target := command + "-" + name
			run := runLine(dir, `open in.csv | `+command+` `+target)
			if run.err != nil {
				t.Fatalf("%s %s: %v", command, target, run.err)
			}
			data, err := os.ReadFile(filepath.Join(dir, target))
			if err != nil {
				t.Fatal(err)
			}
			written[command] = string(data)
			if command == "tee" && !reflect.DeepEqual(columnStrings(run.table, "k"), []string{"a"}) {
				t.Errorf("tee %s: the table was not passed through", target)
			}
		}
		if written["tee"] != written["write"] {
			t.Errorf("%s: tee wrote %q, write wrote %q", name, written["tee"], written["write"])
		}
		if want != "" && written["tee"] != want {
			t.Errorf("%s: tee wrote %q, want %q", name, written["tee"], want)
		}
	}
}
