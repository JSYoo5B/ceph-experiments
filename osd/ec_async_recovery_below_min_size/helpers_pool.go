package ec_async_recovery_below_min_size

import (
	_ "embed"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	pool    = "tc-ec"
	minSize = 3
	// none is the entry of a shard without an OSD.
	none = 2147483647
)

// writeProgram writes objects with librados and reports whether each write had an answer
// within 30 seconds. Any other failure ends it with an error.
//
//go:embed write_objects.py
var writeProgram string

// createPool creates the pool with one placement group. k and m are the numbers of data
// and coding shards in the form of the erasure code profile.
func createPool(lab *harness.Lab, k, m string, minSize int) {
	lab.T.Helper()
	lab.Exec("ceph", "osd", "erasure-code-profile", "set", "tc-profile", k, m, "crush-failure-domain=osd")
	lab.Exec("ceph", "osd", "pool", "create", pool, "1", "1", "erasure", "tc-profile")
	lab.Exec("ceph", "osd", "pool", "set", pool, "min_size", strconv.Itoa(minSize))
}

// write writes count objects and reports whether all got an answer.
func write(lab *harness.Lab, prefix string, count int) bool {
	lab.T.Helper()
	answered := harness.Decode[bool](lab.T, lab.Python(writeProgram, pool, prefix, fmt.Sprint(count)))
	lab.T.Logf("%d writes %s: answered %t", count, prefix, answered)
	return answered
}

func requireWrite(lab *harness.Lab, prefix string, count int) {
	lab.T.Helper()
	if !write(lab, prefix, count) {
		lab.T.Fatalf("control not established: writes %s got no answer: %+v", prefix, readGroup(lab))
	}
}

// placementGroup is the part of "ceph pg ls-by-pool" that the test reads.
type placementGroup struct {
	State  string `json:"state"`
	Up     []int  `json:"up"`
	Acting []int  `json:"acting"`
	Sum    struct {
		Objects  int `json:"num_objects"`
		Degraded int `json:"num_objects_degraded"`
	} `json:"stat_sum"`
}

func shards(osds []int) int {
	n := 0
	for _, osd := range osds {
		if osd != none {
			n++
		}
	}
	return n
}

func (g placementGroup) up() int     { return shards(g.Up) }
func (g placementGroup) acting() int { return shards(g.Acting) }

// behind reports whether a shard that is up misses objects. The shard that is down
// misses one copy of each object, so there must be more.
func (g placementGroup) behind() bool { return g.Sum.Degraded > g.Sum.Objects }

// has reports whether the state has this part.
func (g placementGroup) has(state string) bool {
	return slices.Contains(strings.Split(g.State, "+"), state)
}

// readGroup reads the only placement group of the pool.
func readGroup(lab *harness.Lab) placementGroup {
	lab.T.Helper()
	groups := harness.Decode[struct {
		Stats []placementGroup `json:"pg_stats"`
	}](lab.T, lab.Exec("ceph", "pg", "ls-by-pool", pool, "--format", "json")).Stats
	if len(groups) != 1 {
		lab.T.Fatalf("the pool has %d placement groups, want 1", len(groups))
	}
	lab.T.Logf("%+v", groups[0])
	return groups[0]
}

// waitClean waits until the placement group is clean with this number of shards. The
// manager can report an older state for a few seconds.
func waitClean(lab *harness.Lab, shards int) placementGroup {
	lab.T.Helper()
	group := readGroup(lab)
	for deadline := time.Now().Add(time.Minute); group.State != "active+clean" && time.Now().Before(deadline); group = readGroup(lab) {
		time.Sleep(time.Second)
	}
	if group.State != "active+clean" || group.up() != shards {
		lab.T.Fatalf("condition not established: the placement group: %+v", group)
	}
	return group
}

func requireShardsUp(t *testing.T, g placementGroup, want int) {
	t.Helper()
	if g.up() != want {
		t.Fatalf("condition not established: %d shards are up, want %d: %+v", g.up(), want, g)
	}
}

func requireBehind(t *testing.T, g placementGroup) {
	t.Helper()
	if !g.behind() {
		t.Fatalf("condition not established: the shard that came back misses no objects: %+v", g)
	}
}
