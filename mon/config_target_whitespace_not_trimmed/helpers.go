package config_target_whitespace_not_trimmed

import (
	"context"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// targetsOf returns the targets for which the configuration database has the option.
func targetsOf(lab *harness.Lab, option string) []string {
	lab.T.Helper()
	var targets []string
	for _, entry := range harness.Decode[[]struct {
		Section string `json:"section"`
		Name    string `json:"name"`
	}](lab.T, lab.Exec("ceph", "config", "dump", "--format", "json")) {
		if entry.Name == option {
			targets = append(targets, entry.Section)
		}
	}
	return targets
}

// readOption returns the value of an option in the running OSD.
func readOption(lab *harness.Lab, name string) string {
	lab.T.Helper()
	return harness.Decode[map[string]string](lab.T, lab.Exec("ceph", "tell", "osd.0", "config", "get", name))[name]
}

// waitOption waits up to a minute until the running OSD has the value.
func waitOption(lab *harness.Lab, name, want string) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, 500*time.Millisecond, func(context.Context) (string, bool, error) {
		got := readOption(lab, name)
		return got, got == want, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: %s of the OSD is %q, want %q: %v", name, last.Value, want, err)
	}
}

func requireNoTargets(t *testing.T, targets []string) {
	t.Helper()
	if len(targets) != 0 {
		t.Fatalf("condition not established: the option is already set for %q", targets)
	}
}

func requireWorks(t *testing.T, works bool) {
	t.Helper()
	if !works {
		t.Fatal("control not established: the option for the name alone does not reach the OSD or is not removed")
	}
}
