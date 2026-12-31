package fs_down_with_ephemeral_pins_aborts_mds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// filesystem is the answer of "ceph fs get".
type filesystem struct {
	Map mdsMap `json:"mdsmap"`
}

// mdsMap is the part of "ceph fs get" about the ranks.
type mdsMap struct {
	// In has the ranks that did not stop, whether an MDS holds them or not.
	In   []int `json:"in"`
	Info map[string]struct {
		State string `json:"state"`
	} `json:"info"`
}

func (m mdsMap) active() int {
	n := 0
	for _, mds := range m.Info {
		if mds.State == "up:active" {
			n++
		}
	}
	return n
}

// subtree is an entry of "get subtrees" of an MDS.
type subtree struct {
	Auth bool `json:"is_auth"`
	Dir  struct {
		Path string `json:"path"`
	} `json:"dir"`
}

// fragments returns how many fragments of the directory the MDS is responsible for. A
// distributed pin splits the directory and gives its fragments to the ranks, each as a
// subtree of its own.
func fragments(subtrees []subtree, directory string) int {
	n := 0
	for _, s := range subtrees {
		if s.Auth && s.Dir.Path == directory {
			n++
		}
	}
	return n
}

// daemon is what an MDS showed.
type daemon struct {
	Running bool
	// Assertion is the first failed assertion in the log, if it has one.
	Assertion string
}

func (d daemon) fine() bool { return d == daemon{Running: true} }

// abortedOnPin reports whether the MDS ended because it found no rank for a pin.
func (d daemon) abortedOnPin() bool {
	return !d.Running && strings.Contains(d.Assertion, "hash_into_rank_bucket") && strings.HasSuffix(d.Assertion, "result >= 0 && result < max_mds")
}

// shutdown is the filesystem after it was taken down.
type shutdown struct {
	// Ranks are those that did not stop.
	Ranks   []int
	Daemons []daemon
}

// ended reports whether an MDS ended or has a failed assertion.
func (s shutdown) ended() bool {
	for _, d := range s.Daemons {
		if !d.fine() {
			return true
		}
	}
	return false
}

// down reports whether all ranks stopped while the MDSs run.
func (s shutdown) down() bool { return len(s.Ranks) == 0 && !s.ended() }

// abortedOnPin reports whether an MDS aborted on a pin and a rank did not stop. No MDS may
// have failed in another way.
func (s shutdown) abortedOnPin() bool {
	for _, d := range s.Daemons {
		if !d.fine() && !d.abortedOnPin() {
			return false
		}
	}
	return s.ended() && len(s.Ranks) > 0
}

// waitDistributed waits until both ranks have fragments of the directory.
func waitDistributed(lab *harness.Lab, directory string) {
	lab.T.Helper()
	var last error
	polled, err := harness.Poll(lab.Ctx, 3*time.Minute, 30*time.Second, 2*time.Second, func(ctx context.Context) ([2]int, bool, error) {
		var counts [2]int
		for rank := range counts {
			var subtrees []subtree
			if err := query(ctx, lab, &subtrees, "ceph", "tell", fmt.Sprintf("mds.%s:%d", lab.FS.FilesystemName, rank), "get", "subtrees"); err != nil {
				last = err
				return counts, false, nil
			}
			counts[rank] = fragments(subtrees, directory)
		}
		return counts, counts[0] > 0 && counts[1] > 0, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the ranks have %v fragments of the pinned directory: %v, last failed command: %v", polled.Value, err, last)
	}
	lab.T.Logf("the ranks have %v fragments of the pinned directory", polled.Value)
}

// waitForShutdown waits until no rank is left or an MDS ended.
func waitForShutdown(lab *harness.Lab, limit time.Duration) shutdown {
	lab.T.Helper()
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		if s := readShutdown(lab); s.down() || s.ended() {
			break
		}
	}
	// An MDS that aborts can need a moment to end after its report.
	time.Sleep(5 * time.Second)
	s := readShutdown(lab)
	lab.T.Logf("after \"down true\": %+v", s)
	return s
}

func readShutdown(lab *harness.Lab) shutdown {
	lab.T.Helper()
	fs := harness.Decode[filesystem](lab.T, lab.Exec("ceph", "fs", "get", lab.FS.FilesystemName, "--format", "json"))
	return shutdown{Ranks: fs.Map.In, Daemons: readDaemons(lab)}
}

func requireDown(t *testing.T, s shutdown) {
	t.Helper()
	if !s.down() {
		t.Fatalf("control not established: the filesystem without pins did not go down: %+v", s)
	}
}

// requireReturn brings the filesystem up again. Both ranks must become active, the files
// must have their data, and no MDS may have ended.
func requireReturn(lab *harness.Lab, directory string, files int) {
	lab.T.Helper()
	lab.Exec("ceph", "fs", "set", lab.FS.FilesystemName, "down", "false")
	waitActive(lab, 2)
	requireFiles(lab, directory, files)
	// A standby takes the rank of an MDS that ends, so the ranks do not show it.
	if s := (shutdown{Daemons: readDaemons(lab)}); s.ended() {
		lab.T.Fatalf("an MDS failed after \"down false\": %+v", s)
	}
}

func waitActive(lab *harness.Lab, ranks int) {
	lab.T.Helper()
	var last error
	polled, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (int, bool, error) {
		var fs filesystem
		if err := query(ctx, lab, &fs, "ceph", "fs", "get", lab.FS.FilesystemName, "--format", "json"); err != nil {
			last = err
			return 0, false, nil
		}
		active := fs.Map.active()
		return active, active == ranks, nil
	})
	if err != nil {
		lab.T.Fatalf("the filesystem did not come back with %d active ranks: %d, %v, last failed command: %v", ranks, polled.Value, err, last)
	}
	lab.T.Logf("%d ranks are active after %s", ranks, polled.Elapsed.Round(time.Second))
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

// readDaemons reads the state and the log of every MDS. ceph-mds is the first process of its
// container, so the container stops with it.
func readDaemons(lab *harness.Lab) []daemon {
	lab.T.Helper()
	var daemons []daemon
	for _, mds := range lab.FS.MDSs() {
		container, err := mds.State(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		logs, err := mds.Logs(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			lab.T.Fatal(err)
		}
		daemons = append(daemons, daemon{Running: container.Running, Assertion: failedAssertion(string(log))})
	}
	return daemons
}

// failedAssertion returns the function and the condition of the first failed assertion in
// the log of a daemon. It is empty without one.
func failedAssertion(log string) string {
	lines := strings.Split(log, "\n")
	for i, line := range lines {
		if _, condition, found := strings.Cut(line, "FAILED ceph_assert("); found {
			function := ""
			if i > 0 {
				_, function, _ = strings.Cut(lines[i-1], "In function '")
				function, _, _ = strings.Cut(function, "'")
			}
			return function + ": " + strings.TrimSuffix(strings.TrimSpace(condition), ")")
		}
	}
	return ""
}
