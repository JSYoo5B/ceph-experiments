package schedule_remove

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// schedule returns the arguments of "rbd <command> schedule".
func schedule(command string, args ...string) []string {
	return append(append(append([]string{"rbd"}, strings.Fields(command)...), "schedule"), args...)
}

// addSchedule adds a schedule for all pools. The end of the case removes it.
func addSchedule(lab *harness.Lab, command, interval string) {
	lab.T.Helper()
	lab.Exec(schedule(command, "add", interval)...)
	lab.T.Cleanup(func() {
		lab.Exec(schedule(command, "remove", interval)...)
		requireSchedules(lab, command, 0)
	})
}

// removeSchedule returns the exit code of the command, which must end within 30 seconds.
func removeSchedule(lab *harness.Lab, command string, args ...string) int {
	lab.T.Helper()
	ctx, cancel := context.WithTimeout(lab.Ctx, 30*time.Second)
	defer cancel()
	code, out, err := harness.ExecCombined(ctx, lab.Client, schedule(command, append([]string{"remove"}, args...)...)...)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%s schedule remove %q: exit code %d: %s", command, args, code, out)
	return code
}

// listSchedules returns the schedules of all levels.
func listSchedules(lab *harness.Lab, command string) []json.RawMessage {
	lab.T.Helper()
	return harness.Decode[[]json.RawMessage](lab.T, lab.Exec(schedule(command, "ls", "-R", "--format", "json")...))
}

func requireSchedules(lab *harness.Lab, command string, want int) {
	lab.T.Helper()
	if got := listSchedules(lab, command); len(got) != want {
		lab.T.Fatalf("condition not established: got the %s schedules %s, want %d", command, got, want)
	}
}

func requireSameSchedules(lab *harness.Lab, command string, before []json.RawMessage) {
	lab.T.Helper()
	if got := listSchedules(lab, command); !reflect.DeepEqual(got, before) {
		lab.T.Fatalf("the malformed removal changed the %s schedules from %s to %s", command, before, got)
	}
}

func requireRefused(t *testing.T, codes ...int) {
	t.Helper()
	for _, code := range codes {
		if code != einval {
			t.Fatalf("control not established: the exit codes with a schedule are %v, want EINVAL", codes)
		}
	}
}
