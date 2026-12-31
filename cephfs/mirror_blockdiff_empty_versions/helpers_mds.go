package mirror_blockdiff_empty_versions

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
)

// mds returns the only MDS of the filesystem.
func (s site) mds() *cephfs.MDS {
	s.lab.T.Helper()
	daemons := s.FS.MDSs()
	if len(daemons) != 1 {
		s.lab.T.Fatalf("the filesystem has %d MDS daemons, want one", len(daemons))
	}
	return daemons[0]
}

// mdsProcess is one observation of the MDS: the state of its container and, while the
// container runs, the GID of the active daemon in the FSMap.
type mdsProcess struct {
	Running   bool
	Status    string
	ExitCode  int
	StartedAt string
	GID       uint64
}

func (p mdsProcess) String() string {
	text := fmt.Sprintf("container status %s, exit code %d, started %s", p.Status, p.ExitCode, p.StartedAt)
	if p.Running {
		text += fmt.Sprintf(", GID %d", p.GID)
	}
	return text
}

// failedAfter reports whether p is the end of the process before: its container has stopped
// with a failure and was not started again.
func (p mdsProcess) failedAfter(before mdsProcess) bool {
	return !p.Running && p.StartedAt == before.StartedAt && p.ExitCode != 0
}

// readMDS reads the state of the MDS container. While it runs, its daemon must be the only
// active one of the filesystem.
func (s site) readMDS() mdsProcess {
	s.lab.T.Helper()
	mds := s.mds()
	state, err := mds.State(s.lab.Ctx)
	if err != nil {
		s.lab.T.Fatalf("the MDS was not observed: %v", err)
	}
	p := mdsProcess{Running: state.Running, Status: string(state.Status), ExitCode: state.ExitCode, StartedAt: state.StartedAt}
	if p.StartedAt == "" {
		s.lab.T.Fatalf("the MDS was not observed: its container has no start time: %s", p)
	}
	if p.Running {
		status, err := s.FS.MDSStatus(s.lab.Ctx)
		if err != nil {
			s.lab.T.Fatalf("the MDS was not observed: %s: %v", p, err)
		}
		if len(status.Active) != 1 || status.Active[0].Name != mds.DaemonName || status.Active[0].GID == 0 {
			s.lab.T.Fatalf("the MDS was not observed: the active daemons are %+v, want only %s with a GID", status.Active, mds.DaemonName)
		}
		p.GID = status.Active[0].GID
	}
	s.lab.T.Logf("source MDS: %s", p)
	return p
}

func (s site) requireLiveMDS() mdsProcess {
	s.lab.T.Helper()
	p := s.readMDS()
	if !p.Running {
		s.lab.T.Fatalf("condition not established: the MDS does not run: %s", p)
	}
	return p
}

func (s site) requireSameMDS(want mdsProcess) {
	s.lab.T.Helper()
	if got := s.readMDS(); got != want {
		s.lab.T.Fatalf("control not established: the MDS is another process than before: %s, then %s", want, got)
	}
}

// countBlockdiffRequests returns how many requests for changed blocks the MDS has served.
func (s site) countBlockdiffRequests() uint64 {
	s.lab.T.Helper()
	dump, err := s.Cluster.Ceph(s.lab.Ctx, "tell", "mds."+s.mds().DaemonName, "perf", "dump", "mds_server")
	if err != nil {
		s.lab.T.Fatalf("the requests of the MDS were not observed: %v", err)
	}
	count, err := blockdiffRequests(dump)
	if err != nil {
		s.lab.T.Fatal(err)
	}
	s.lab.T.Logf("the MDS has served %d blockdiff requests", count)
	return count
}

func (s site) requireMoreRequests(before uint64) {
	s.lab.T.Helper()
	if now := s.countBlockdiffRequests(); now <= before {
		s.lab.T.Fatalf("control not established: the mirror has not asked for changed blocks: %d requests before, %d now", before, now)
	}
}

// blockdiffRequests reads the JSON of an MDS "perf dump mds_server" and
// returns how many blockdiff requests the daemon served: the sample count
// of its blockdiff latency counter. The count must be in the dump as a
// number. A count of 0 is an observation; a dump without the counter, or
// with a missing or null count, is not.
func blockdiffRequests(dump []byte) (uint64, error) {
	var raw struct {
		Server *struct {
			Blockdiff *struct {
				Count *uint64 `json:"avgcount"`
			} `json:"req_blockdiff_latency"`
		} `json:"mds_server"`
	}
	if err := json.Unmarshal(dump, &raw); err != nil {
		return 0, fmt.Errorf("MDS counters %s: %w", dump, err)
	}
	if raw.Server == nil || raw.Server.Blockdiff == nil || raw.Server.Blockdiff.Count == nil {
		return 0, fmt.Errorf("MDS counters %s: no mds_server.req_blockdiff_latency.avgcount", dump)
	}
	return *raw.Server.Blockdiff.Count, nil
}

// The two parts of the MDS log that identify the abort: the assertion that an interval has a
// length, and, in the backtrace after it, the function that aggregates the object versions
// for a blockdiff request.
const (
	abortAssertion = "FAILED ceph_assert(len > 0)"
	abortFrame     = "MDCache::aggregate_snap_sets("
)

// logHasAbort reads the log of the MDS to its end and reports whether it has the assertion
// and then the function.
func (s site) logHasAbort() bool {
	s.lab.T.Helper()
	ctx, cancel := context.WithTimeout(s.lab.Ctx, time.Minute)
	defer cancel()
	logs, err := s.mds().Logs(ctx)
	if err != nil {
		s.lab.T.Fatalf("the log of the MDS was not observed: %v", err)
	}
	var found []string
	scanner := bufio.NewScanner(logs)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		if line := scanner.Text(); strings.Contains(line, abortAssertion) || strings.Contains(line, abortFrame) {
			found = append(found, line)
		}
	}
	if err := errors.Join(scanner.Err(), logs.Close()); err != nil {
		s.lab.T.Fatalf("the log of the MDS was not observed to its end: %v", err)
	}
	s.lab.T.Logf("lines of the abort in the MDS log: %q", found)
	return hasAbort(found)
}

// hasAbort reports whether the assertion is in the lines and the function in a later one.
func hasAbort(lines []string) bool {
	asserted := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, abortAssertion) })
	return asserted >= 0 && slices.ContainsFunc(lines[asserted+1:], func(line string) bool { return strings.Contains(line, abortFrame) })
}
