package omap_datalog_info_without_shard

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// logPool is where the default zone has its logs.
	logPool = "default.rgw.log"
	// shards is the default of rgw_data_log_num_shards.
	shards = 128
)

// status is what the command about the state of the data log gave.
type status struct {
	ExitCode int
	// Shards is the number of shards in the answer, and Empty tells whether none of them has
	// an entry.
	Shards int
	Empty  bool
	// EndOfBuffer tells whether the command failed because a reply ended too early.
	EndOfBuffer bool
}

// createLog creates the empty objects of the first shards. A zone that finds such an object
// takes its data log for one of type omap.
func createLog(lab *harness.Lab, objects int) {
	lab.T.Helper()
	lab.Exec("ceph", "osd", "pool", "create", logPool, "8")
	lab.Exec("ceph", "osd", "pool", "application", "enable", logPool, "rgw")
	lab.Exec("sh", "-ec", `for shard in $(seq 0 $(($1 - 1))); do rados --pool "$0" create "data_log.$shard"; done`, logPool, strconv.Itoa(objects))
}

func readStatus(lab *harness.Lab) status {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "radosgw-admin", "datalog", "status")
	if err != nil {
		lab.T.Fatal(err)
	}
	got := parseStatus(lab.T, code, string(out))
	lab.T.Logf("%+v", got)
	if code != 0 {
		lab.T.Logf("%s", out)
	}
	return got
}

func parseStatus(t *testing.T, code int, out string) status {
	t.Helper()
	if code != 0 {
		return status{ExitCode: code, EndOfBuffer: strings.Contains(out, "End of buffer")}
	}
	var answer []struct {
		Marker string `json:"marker"`
	}
	// The log of the command can precede the document, which begins on a line of its own.
	if start := strings.Index("\n"+out, "\n["); start >= 0 {
		out = out[start:]
	}
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		t.Fatalf("decode %q: %v", out, err)
	}
	got := status{Shards: len(answer), Empty: true}
	for _, shard := range answer {
		got.Empty = got.Empty && shard.Marker == ""
	}
	return got
}

// requireObjects requires that the log still has only the objects of the first shards. A log
// of the other type, fifo, would have created the rest.
func requireObjects(lab *harness.Lab, objects int) {
	lab.T.Helper()
	names := strings.Fields(lab.Exec("rados", "--pool", logPool, "ls"))
	names = slices.DeleteFunc(names, func(name string) bool { return !strings.HasPrefix(name, "data_log.") })
	if len(names) != objects {
		lab.T.Fatalf("condition not established: the log has %d objects, want %d", len(names), objects)
	}
}
