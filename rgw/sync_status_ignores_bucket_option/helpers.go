package sync_status_ignores_bucket_option

import (
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// answer is the exit status and the output of a command.
type answer struct {
	Exit   int
	Output string
}

// isZoneStatus tells whether the command printed the state of the replication of a zone.
func (a answer) isZoneStatus() bool {
	return a.Exit == 0 && strings.Contains(a.Output, "metadata sync") && strings.Contains(a.Output, "data sync source")
}

// namesBucketCommand tells whether the command failed and named the one for buckets.
func (a answer) namesBucketCommand() bool {
	return a.Exit != 0 && strings.Contains(a.Output, "bucket sync status")
}

// radosgwAdmin runs a command in the second zone, which replicates the first one.
func radosgwAdmin(lab *harness.Lab, args ...string) answer {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Zone("second").Gateway, append([]string{"radosgw-admin"}, args...)...)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%q: exit status %d\n%s", args, code, out)
	return answer{code, string(out)}
}

func requireZoneStatus(t *testing.T, a answer) {
	t.Helper()
	if !a.isZoneStatus() {
		t.Fatalf("control not established: the state of the zone: %+v", a)
	}
}

func requireFailure(t *testing.T, a answer) {
	t.Helper()
	if a.Exit == 0 {
		t.Fatalf("control not established: the state of the missing bucket: %+v", a)
	}
}
