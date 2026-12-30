package config_target_whitespace_not_trimmed_test

import (
	"context"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestConfigTarget reports whether spaces behind the target of an option make another target.
func TestConfigTarget(t *testing.T) {
	// Given an OSD that gets an option for its name and loses it with the removal.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", target, option, value)
	waitOption(t, lab, option, value)
	lab.Exec("ceph", "config", "rm", target, option)
	waitOption(t, lab, option, defaultValue)
	if left := sections(database(t, lab)); len(left) != 0 {
		t.Fatalf("control not established: the option is still set for %q", left)
	}

	// When the option is set for the name with two spaces behind it, and removed for the
	// name alone. Another option shows when the OSD has the configuration after the first
	// command.
	lab.Exec("ceph", "config", "set", spaced, option, value)
	lab.Exec("ceph", "config", "set", target, "debug_objclass", value)
	waitOption(t, lab, "debug_objclass", value)
	o := observation{Value: read(t, lab, option), Set: sections(database(t, lab))}
	lab.Exec("ceph", "config", "rm", target, option)
	o.Unset = sections(database(t, lab))
	t.Logf("%+q", o)

	// Then an affected monitor keeps the option for a target that no daemon has, and a fixed
	// one stores and removes it for the OSD.
	lab.Report(judge(o))
}

func database(t *testing.T, lab *harness.Lab) []entry {
	t.Helper()
	return harness.Decode[[]entry](t, lab.Exec("ceph", "config", "dump", "--format", "json"))
}

// read returns the value of an option in the running OSD.
func read(t *testing.T, lab *harness.Lab, name string) string {
	t.Helper()
	return harness.Decode[map[string]string](t, lab.Exec("ceph", "tell", target, "config", "get", name))[name]
}

func waitOption(t *testing.T, lab *harness.Lab, name, want string) {
	t.Helper()
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, 500*time.Millisecond, func(context.Context) (string, bool, error) {
		got := read(t, lab, name)
		return got, got == want, nil
	})
	if err != nil {
		t.Fatalf("control not established: %s of the OSD is %q, want %q: %v", name, last.Value, want, err)
	}
}
