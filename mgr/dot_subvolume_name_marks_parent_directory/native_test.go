package dot_subvolume_name_marks_parent_directory_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// readFlag prints the flag for a subvolume of a directory.
//
//go:embed flag.py
var readFlag string

const (
	filesystem = "tc-fs"
	exitNoEnt  = 2
)

// TestDotSubvolume reports whether a command for a subvolume with the name "." or "..", or
// without a name, makes a subvolume of a parent directory.
func TestDotSubvolume(t *testing.T) {
	// Given groups with a subvolume in each. A command for an unknown name fails and marks
	// no directory.
	lab := harness.Start(t)
	groups := []string{"tc-dot", "tc-empty", "tc-dots"}
	for _, group := range groups {
		lab.Exec("ceph", "fs", "subvolumegroup", "create", filesystem, group)
		if code := create(t, lab, group, "first"); code != 0 {
			t.Fatalf("control not established: the create of a subvolume in %s: exit status %d", group, code)
		}
	}
	if code := run(t, lab, "info", filesystem, "unknown", "--group_name", groups[0]); code != exitNoEnt {
		t.Fatalf("control not established: an unknown name: exit status %d", code)
	}
	for _, path := range []string{"/volumes", "/volumes/tc-dot", "/volumes/tc-empty"} {
		if f := flag(t, lab, path); f != "0" {
			t.Fatalf("control not established: the flag of %s is %q", path, f)
		}
	}

	// When commands get the names. The last one leads to the directory of all groups.
	names := map[string]observation{}
	for _, c := range []struct {
		name, group, directory string
		command                []string
	}{
		{".", "tc-dot", "/volumes/tc-dot", []string{"info", filesystem, "."}},
		{"", "tc-empty", "/volumes/tc-empty", []string{"metadata", "set", filesystem, "", "key", "value"}},
		{"..", "tc-dots", "/volumes", []string{"info", filesystem, ".."}},
	} {
		o := observation{Command: run(t, lab, append(c.command, "--group_name", c.group)...)}
		o.Flag = flag(t, lab, c.directory)
		o.Create = create(t, lab, c.group, "second")
		t.Logf("%q: %+v", c.name, o)
		names[c.name] = o
	}

	// Then an affected version marks the directory, and no subvolume can be created below
	// it. A fixed one refuses the names.
	lab.Report(judge(names))
}

func create(t *testing.T, lab *harness.Lab, group, name string) int {
	t.Helper()
	return run(t, lab, "create", filesystem, name, "--group_name", group)
}

// run runs a command for subvolumes and returns its exit status.
func run(t *testing.T, lab *harness.Lab, args ...string) int {
	t.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, append([]string{"ceph", "fs", "subvolume"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%q: exit status %d: %s", args, code, out)
	return code
}

func flag(t *testing.T, lab *harness.Lab, path string) string {
	t.Helper()
	return harness.Decode[string](t, lab.Python(readFlag, filesystem, path))
}
