package mirror_blockdiff_empty_versions

import "testing"

func TestHasAbort(t *testing.T) {
	const (
		assertion = "/src/include/interval_set.h: 493: FAILED ceph_assert(len > 0)"
		frame     = " 4: (MDCache::aggregate_snap_sets(std::vector<...> const&, CInode*, CInode*, BlockDiff*, Context*)+0x633) [0x55d0]"
	)
	for name, c := range map[string]struct {
		lines []string
		want  bool
	}{
		"the assertion in the function":           {[]string{assertion, frame}, true},
		"a frame before both":                     {[]string{frame, assertion, frame}, true},
		"the assertion twice":                     {[]string{assertion, assertion, frame}, true},
		"nothing":                                 {nil, false},
		"another assertion in the function":       {[]string{"FAILED ceph_assert(it != end)", frame}, false},
		"the assertion elsewhere":                 {[]string{assertion}, false},
		"only the function":                       {[]string{frame}, false},
		"the function only before":                {[]string{frame, assertion}, false},
		"a debug line of the function afterwards": {[]string{assertion, "mds.0.cache aggregate_snap_sets: hole: [0~0]"}, false},
	} {
		if got := hasAbort(c.lines); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}

func TestFailedAfter(t *testing.T) {
	before := mdsProcess{Running: true, Status: "running", StartedAt: "2026-01-01T00:00:00Z", GID: 4214}
	for name, c := range map[string]struct {
		after mdsProcess
		want  bool
	}{
		"it ended with a failure":  {mdsProcess{Status: "exited", ExitCode: 1, StartedAt: before.StartedAt}, true},
		"it still runs":            {before, false},
		"it ended without failure": {mdsProcess{Status: "exited", StartedAt: before.StartedAt}, false},
		"another process ended":    {mdsProcess{Status: "exited", ExitCode: 1, StartedAt: "2026-01-01T00:05:00Z"}, false},
	} {
		if got := c.after.failedAfter(before); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}

// These listings are synthetic "rados listsnaps" documents.
func TestVersionSizesReadsTheCloneOfTheSnapshotAndTheHead(t *testing.T) {
	for _, tc := range []struct {
		name, listing string
		previous      uint64
		clone, head   uint64
		wantErr       bool
	}{
		{name: "empty clone and empty head", previous: 3, listing: `{"name":"x","clones":[{"id":2,"snapshots":[{"id":2}],"size":1048576},{"id":3,"snapshots":[{"id":3}],"size":0},{"id":"head","snapshots":[],"size":0}]}`},
		{name: "nonempty clone and empty head", previous: 2, clone: 1048576, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}],"size":1048576},{"id":"head","snapshots":[],"size":0}]}`},
		{name: "nonempty clone and nonempty head", previous: 2, clone: 1048576, head: 1048576, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}],"size":1048576,"overlap":[{"offset":65536,"length":983040}]},{"id":"head","snapshots":[],"size":1048576}]}`},
		{name: "a clone that holds an older and the previous snapshot", previous: 3, clone: 7, listing: `{"clones":[{"id":3,"snapshots":[{"id":2},{"id":3}],"size":7},{"id":"head","snapshots":[],"size":0}]}`},
		{name: "a head without a list of snapshots", previous: 2, clone: 7, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}],"size":7},{"id":"head","size":0}]}`},
		{name: "a clone that holds a newer snapshot too", previous: 2, listing: `{"clones":[{"id":3,"snapshots":[{"id":2},{"id":3}],"size":7},{"id":"head","snapshots":[],"size":0}]}`, wantErr: true},
		{name: "no clone of the snapshot", previous: 3, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}],"size":1048576},{"id":"head","snapshots":[],"size":0}]}`, wantErr: true},
		{name: "two clones of the snapshot", previous: 2, listing: `{"clones":[{"id":1,"snapshots":[{"id":2}],"size":0},{"id":2,"snapshots":[{"id":2}],"size":0},{"id":"head","snapshots":[],"size":0}]}`, wantErr: true},
		{name: "a newer clone", previous: 2, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}],"size":1},{"id":3,"snapshots":[{"id":3}],"size":0},{"id":"head","snapshots":[],"size":0}]}`, wantErr: true},
		{name: "no head", previous: 2, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}],"size":0}]}`, wantErr: true},
		{name: "two heads", previous: 2, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}],"size":0},{"id":"head","size":0},{"id":"head","size":0}]}`, wantErr: true},
		// A size, an ID or a list that is missing or null is not a zero.
		{name: "a clone without a size", previous: 2, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}]},{"id":"head","snapshots":[],"size":0}]}`, wantErr: true},
		{name: "a clone with a null size", previous: 2, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}],"size":null},{"id":"head","snapshots":[],"size":0}]}`, wantErr: true},
		{name: "a head without a size", previous: 2, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}],"size":0},{"id":"head","snapshots":[]}]}`, wantErr: true},
		{name: "a head with a null size", previous: 2, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}],"size":0},{"id":"head","snapshots":[],"size":null}]}`, wantErr: true},
		{name: "a version without an ID", previous: 2, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}],"size":5},{"snapshots":[],"size":0},{"id":"head","snapshots":[],"size":0}]}`, wantErr: true},
		{name: "a version with a null ID", previous: 2, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}],"size":5},{"id":null,"snapshots":[],"size":0},{"id":"head","snapshots":[],"size":0}]}`, wantErr: true},
		{name: "a version with another text as ID", previous: 2, listing: `{"clones":[{"id":2,"snapshots":[{"id":2}],"size":5},{"id":"snapdir","snapshots":[],"size":0},{"id":"head","snapshots":[],"size":0}]}`, wantErr: true},
		{name: "a snapshot without an ID", previous: 2, listing: `{"clones":[{"id":2,"snapshots":[{}],"size":5},{"id":2,"snapshots":[{"id":2}],"size":5},{"id":"head","snapshots":[],"size":0}]}`, wantErr: true},
		{name: "a snapshot with a null ID", previous: 2, listing: `{"clones":[{"id":2,"snapshots":[{"id":null},{"id":2}],"size":5},{"id":"head","snapshots":[],"size":0}]}`, wantErr: true},
		{name: "a clone without a list of snapshots", previous: 2, listing: `{"clones":[{"id":2,"size":5},{"id":"head","snapshots":[],"size":0}]}`, wantErr: true},
		{name: "a previous snapshot of zero and a snapshot ID of zero", previous: 0, listing: `{"clones":[{"id":1,"snapshots":[{"id":0}],"size":0},{"id":"head","snapshots":[],"size":0}]}`, wantErr: true},
		{name: "no versions", previous: 2, listing: `{"clones":[]}`, wantErr: true},
		{name: "no list of versions", previous: 2, listing: `{"name":"x"}`, wantErr: true},
		{name: "a null list of versions", previous: 2, listing: `{"clones":null}`, wantErr: true},
		{name: "an error text", previous: 2, listing: `error listing snap shots: (2) No such file or directory`, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clone, head, err := versionSizes([]byte(tc.listing), tc.previous)
			if (err != nil) != tc.wantErr {
				t.Fatalf("error %v, want one: %t", err, tc.wantErr)
			}
			if err == nil && (clone != tc.clone || head != tc.head) {
				t.Fatalf("sizes %d and %d, want %d and %d", clone, head, tc.clone, tc.head)
			}
		})
	}
}

// These dumps are synthetic "perf dump mds_server" documents.
func TestBlockdiffRequestsTellsAnObservedZeroFromAMissingCount(t *testing.T) {
	for _, tc := range []struct {
		name, dump string
		want       uint64
		wantErr    bool
	}{
		{name: "a count", dump: `{"mds_server":{"req_blockdiff_latency":{"avgcount":4,"sum":0.01,"avgtime":0.0025}}}`, want: 4},
		{name: "a count of zero", dump: `{"mds_server":{"req_blockdiff_latency":{"avgcount":0,"sum":0,"avgtime":0}}}`},
		{name: "no count", dump: `{"mds_server":{"req_blockdiff_latency":{"sum":0.01}}}`, wantErr: true},
		{name: "a null count", dump: `{"mds_server":{"req_blockdiff_latency":{"avgcount":null}}}`, wantErr: true},
		{name: "a text count", dump: `{"mds_server":{"req_blockdiff_latency":{"avgcount":"4"}}}`, wantErr: true},
		{name: "a negative count", dump: `{"mds_server":{"req_blockdiff_latency":{"avgcount":-1}}}`, wantErr: true},
		{name: "a null counter", dump: `{"mds_server":{"req_blockdiff_latency":null}}`, wantErr: true},
		{name: "no blockdiff counter", dump: `{"mds_server":{"req_create_latency":{"avgcount":4}}}`, wantErr: true},
		{name: "no server section", dump: `{}`, wantErr: true},
		{name: "a null server section", dump: `{"mds_server":null}`, wantErr: true},
		{name: "an error text", dump: `Error ENOENT: problem getting command descriptions from mds.a`, wantErr: true},
		{name: "nothing", dump: ``, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := blockdiffRequests([]byte(tc.dump))
			if (err != nil) != tc.wantErr {
				t.Fatalf("error %v, want one: %t", err, tc.wantErr)
			}
			if err == nil && got != tc.want {
				t.Fatalf("count %d, want %d", got, tc.want)
			}
		})
	}
}
