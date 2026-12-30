package fs_down_with_ephemeral_pins_aborts_mds_test

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// filesProgram makes, pins and reads the files.
//
//go:embed files.py
var filesProgram string

// TestDownWithEphemeralPins reports whether an MDS aborts when a filesystem with
// ephemeral pins is taken down.
func TestDownWithEphemeralPins(t *testing.T) {
	// Given a filesystem with two active MDSs and a standby. Without pins it goes
	// down and comes back.
	lab := harness.Start(t)
	if err := lab.FS.ScaleMDS(lab.Ctx, 2, 1); err != nil {
		t.Fatal(err)
	}
	requireFiles(t, lab, "create")
	if s := takeDown(t, lab); !s.down() {
		t.Fatalf("control not established: the filesystem without pins did not go down: %+v", s)
	}
	bringUp(t, lab)
	requireFiles(t, lab, "pin")
	waitDistributed(t, lab)

	// When it is taken down while its directories are pinned to both ranks.
	s := takeDown(t, lab)

	// Then an affected MDS aborts, because no rank is left for a pin, and with a
	// fixed one both ranks stop and the filesystem comes back with its data.
	symptoms, err := judge(s)
	if err == nil && len(symptoms) == 0 {
		bringUp(t, lab)
		requireFiles(t, lab, "read")
		// A standby takes the rank of an MDS that ends, so the ranks do not show it.
		if s := (state{Daemons: readDaemons(t, lab)}); s.ended() {
			t.Fatalf("an MDS failed after \"down false\": %+v", s)
		}
	}
	lab.Report(symptoms, err)
}

func requireFiles(t *testing.T, lab *harness.Lab, action string) {
	t.Helper()
	if found := strings.TrimSpace(lab.Python(filesProgram, lab.FS.FilesystemName, action)); found != "16" {
		t.Fatalf("%s files: %s of 16 have their data", action, found)
	}
}

// takeDown takes the filesystem down and waits until no rank is left or an MDS
// ended, at most three minutes.
func takeDown(t *testing.T, lab *harness.Lab) state {
	t.Helper()
	lab.Exec("ceph", "fs", "set", lab.FS.FilesystemName, "down", "true")
	var s state
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		s = state{Ranks: readMap(t, lab).In, Daemons: readDaemons(t, lab)}
		if s.down() || s.ended() {
			break
		}
	}
	// An MDS that aborts can need a moment to end after its report.
	time.Sleep(5 * time.Second)
	s = state{Ranks: readMap(t, lab).In, Daemons: readDaemons(t, lab)}
	t.Logf("after \"down true\": %+v", s)
	return s
}

// bringUp ends the shutdown and waits until both ranks are active.
func bringUp(t *testing.T, lab *harness.Lab) {
	t.Helper()
	lab.Exec("ceph", "fs", "set", lab.FS.FilesystemName, "down", "false")
	var last error
	polled, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (int, bool, error) {
		var fs filesystem
		if err := query(ctx, lab, &fs, "ceph", "fs", "get", lab.FS.FilesystemName, "--format", "json"); err != nil {
			last = err
			return 0, false, nil
		}
		active := fs.Map.active()
		return active, active == 2, nil
	})
	if err != nil {
		t.Fatalf("the filesystem did not come back with two active ranks: %d, %v, last failed command: %v", polled.Value, err, last)
	}
	t.Logf("two ranks are active %s after \"down false\"", polled.Elapsed.Round(time.Second))
}

// waitDistributed waits until both ranks have fragments of the pinned directory.
func waitDistributed(t *testing.T, lab *harness.Lab) {
	t.Helper()
	var last error
	polled, err := harness.Poll(lab.Ctx, 3*time.Minute, 30*time.Second, 2*time.Second, func(ctx context.Context) ([2]int, bool, error) {
		var counts [2]int
		for rank, name := range []string{"0", "1"} {
			var subtrees []subtree
			if err := query(ctx, lab, &subtrees, "ceph", "tell", "mds."+lab.FS.FilesystemName+":"+name, "get", "subtrees"); err != nil {
				last = err
				return counts, false, nil
			}
			counts[rank] = pinned(subtrees)
		}
		return counts, counts[0] > 0 && counts[1] > 0, nil
	})
	if err != nil {
		t.Fatalf("condition not established: the ranks have %v fragments of the pinned directory: %v, last failed command: %v", polled.Value, err, last)
	}
	t.Logf("the ranks have %v fragments of the pinned directory", polled.Value)
}

// query runs a command within ctx and decodes its standard output into value. A rank that
// is not ready can refuse a command for a moment, so a probe tries it again.
func query(ctx context.Context, lab *harness.Lab, value any, args ...string) error {
	code, out, err := harness.ExecCombined(ctx, lab.Client, append([]string{"sh", "-c", `exec "$0" "$@" 2>/dev/null`}, args...)...)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("%q: exit status %d", args, code)
	}
	return json.Unmarshal(out, value)
}

// filesystem is the answer of "ceph fs get".
type filesystem struct {
	Map mdsMap `json:"mdsmap"`
}

func readMap(t *testing.T, lab *harness.Lab) mdsMap {
	t.Helper()
	return harness.Decode[filesystem](t, lab.Exec("ceph", "fs", "get", lab.FS.FilesystemName, "--format", "json")).Map
}

// readDaemons reads the state and the log of every MDS. ceph-mds is the first
// process of its container, so the container stops with it.
func readDaemons(t *testing.T, lab *harness.Lab) []daemon {
	t.Helper()
	var daemons []daemon
	for _, mds := range lab.FS.MDSs() {
		container, err := mds.State(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		logs, err := mds.Logs(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			t.Fatal(err)
		}
		daemons = append(daemons, daemon{Running: container.Running, Assertion: failedAssertion(string(log))})
	}
	return daemons
}
