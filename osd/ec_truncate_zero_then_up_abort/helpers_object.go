package ec_truncate_zero_then_up_abort

import (
	_ "embed"
	"strconv"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// truncateProgram truncates with librados, because the rados command cannot do two truncates
// in one operation.
//
//go:embed truncate_object.py
var truncateProgram string

// createErasureCodedPool creates a pool with two data shards and one coding
// shard that serves I/O also without one of them.
func createErasureCodedPool(lab *harness.Lab, name string) {
	lab.T.Helper()
	if _, err := lab.Cluster.CreatePool(lab.Ctx, ceph.PoolConfig{
		Name: name, Application: "rados", PGNum: 8, MinSize: 2,
		ErasureCode: &ceph.ErasureCodeConfig{K: 2, M: 1, AllowOverwrites: true},
	}); err != nil {
		lab.T.Fatal(err)
	}
	lab.WaitClean(lab.Site)
}

// writeObject writes an object without a zero.
func writeObject(lab *harness.Lab, pool, name string, size int) {
	lab.T.Helper()
	lab.Exec("sh", "-ec", `head -c "$2" /dev/zero | tr '\0' x >/tmp/object && rados --pool "$0" put "$1" /tmp/object`, pool, name, strconv.Itoa(size))
}

// truncate sends the operations one after another and tells whether all got an answer. It
// waits at most 45 seconds for each.
func truncate(lab *harness.Lab, pool, name string, operations [][]int) bool {
	lab.T.Helper()
	args := []string{pool, name}
	for _, sizes := range operations {
		var texts []string
		for _, size := range sizes {
			texts = append(texts, strconv.Itoa(size))
		}
		args = append(args, strings.Join(texts, ","))
	}
	answered := harness.Decode[bool](lab.T, lab.Python(truncateProgram, args...))
	lab.T.Logf("%s/%s, truncates %v: answered %t", pool, name, operations, answered)
	return answered
}

func requireDone(t *testing.T, answered bool, osds []osd) {
	t.Helper()
	if !answered || !allRun(osds) {
		t.Fatalf("control not established: the truncates have the answer %t, and the OSDs are: %+v", answered, osds)
	}
}

func requireZeros(lab *harness.Lab, pool, name string, size int) {
	lab.T.Helper()
	if got := lab.Exec("rados", "--pool", pool, "get", name, "-"); got != strings.Repeat("\x00", size) {
		lab.T.Fatalf("%s/%s does not have %d zeros, but %d bytes: %.32q", pool, name, size, len(got), got)
	}
}
