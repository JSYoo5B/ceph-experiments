package fast_ec_truncate_stripe_aligned

import (
	"bytes"
	"encoding/base64"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

const pool = "erasure"

// createErasureCodedPool creates the pool, which serves I/O also without one of its three
// shards.
func createErasureCodedPool(lab *harness.Lab) {
	lab.T.Helper()
	if _, err := lab.Cluster.CreatePool(lab.Ctx, ceph.PoolConfig{
		Name: pool, Application: "rados", PGNum: 8, MinSize: 2,
		ErasureCode: &ceph.ErasureCodeConfig{K: 2, M: 1, AllowOverwrites: true},
	}); err != nil {
		lab.T.Fatal(err)
	}
	lab.WaitClean(lab.Site)
}

// payload returns bytes that differ between the stripes.
func payload(size int) []byte {
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i % 251)
	}
	return data
}

func writeObject(lab *harness.Lab, name string, content []byte) {
	lab.T.Helper()
	const path = "/tmp/object"
	if err := lab.Client.CopyToContainer(lab.Ctx, content, path, 0o600); err != nil {
		lab.T.Fatal(err)
	}
	lab.Exec("rados", "--pool", pool, "put", name, path)
}

// truncate tells whether the truncate got an answer in 45 seconds. The client sends the
// operation again to the next primary OSD, so the limit ends the wait when none is left. Any
// other failure ends the test.
func truncate(lab *harness.Lab, name string, size int) bool {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "rados", "--rados_osd_op_timeout", "45", "--pool", pool, "truncate", name, strconv.Itoa(size))
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("truncate to %d: exit code %d: %s", size, code, out)
	if code != 0 && !bytes.Contains(out, []byte("(110) Connection timed out")) {
		lab.T.Fatalf("the truncate failed for another reason than a missing answer: exit code %d: %s", code, out)
	}
	return code == 0
}

func requireDone(t *testing.T, answered bool, osds []osd) {
	t.Helper()
	if !answered || !allRun(osds) {
		t.Fatalf("control not established: the truncate has the answer %t, and the OSDs are: %+v", answered, osds)
	}
}

func requireContent(lab *harness.Lab, name string, want []byte) {
	lab.T.Helper()
	encoded := lab.Exec("sh", "-ec", `rados --pool "$0" get "$1" /tmp/read >/dev/null && base64 -w0 /tmp/read`, pool, name)
	got, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		lab.T.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		lab.T.Fatalf("the object does not have the first %d bytes of the write, but %d bytes: %.32x", len(want), len(got), got)
	}
}
