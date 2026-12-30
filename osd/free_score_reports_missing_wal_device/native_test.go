package free_score_reports_missing_wal_device_test

import (
	"fmt"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

var commands = []string{"free-score", "free-dump"}

// TestFreeScore reports whether ceph-bluestore-tool prints a failure for devices that a store
// does not have.
func TestFreeScore(t *testing.T) {
	// Given three stores: with a data file only, also with a DB file, and with all three
	// devices. The tool answers for all devices of the last one.
	lab := harness.Start(t)
	complete := newStore(t, lab, 90, []string{block, db, wal}, nil, "--bluestore-block-db-create=true", "--bluestore-block-wal-create=true")
	for command, o := range complete.Commands {
		if !o.answersOnly(complete.Devices...) {
			t.Fatalf("control not established: %s with all devices: %+v", command, o)
		}
	}

	// When the tool reads the stores that lack a device. Then an affected version prints a
	// failure for each one, and a fixed one only answers for the devices that are there.
	lab.Report(judge([]store{
		newStore(t, lab, 91, []string{block}, []string{db, wal}),
		newStore(t, lab, 92, []string{block, db}, []string{wal}, "--bluestore-block-db-create=true"),
	}))
}

// newStore makes the store of an OSD in files and runs the commands for it.
func newStore(t *testing.T, lab *harness.Lab, id int, devices, missing []string, options ...string) store {
	t.Helper()
	path := fmt.Sprintf("/tmp/tc-osd-%d", id)
	lab.Exec("mkdir", path)
	lab.Exec(append([]string{"ceph-osd", "--mkfs", "--no-mon-config", "-i", fmt.Sprint(id),
		"--fsid", lab.Exec("ceph", "fsid"), "--osd-uuid", lab.Exec("uuidgen"), "--osd-data", path, "--osd-objectstore", "bluestore",
		"--bluestore-block-size", "1073741824", "--bluestore-block-db-size", "268435456", "--bluestore-block-wal-size", "134217728"}, options...)...)
	s := store{devices, missing, map[string]observation{}}
	for _, command := range commands {
		errors := "/tmp/" + command + ".err"
		// The log goes to the same output by default and can split a line of the tool.
		code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "sh", "-c", `exec ceph-bluestore-tool "$1" --path "$2" --err-to-stderr=false 2>"$3"`, "sh", command, path, errors)
		if err != nil {
			t.Fatal(err)
		}
		s.Commands[command] = parse(code, string(out), lab.Exec("cat", errors))
		t.Logf("%s with %q: %+v", command, devices, s.Commands[command])
	}
	return s
}
