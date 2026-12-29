package librados_remove_hangs_when_full_test

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// quota is the number of objects at which the pool is full. The test writes more,
// so that the pool stays full after the removal of one.
const quota = 5

// poolIO writes or removes objects with librados.
//
//go:embed pool_io.py
var poolIO string

// TestRemoveWhenFull reports whether the default remove call of librados gets no
// answer while the pool is full.
func TestRemoveWhenFull(t *testing.T) {
	// Given a pool with a quota of objects that a client can remove from until it
	// is full, and that then holds writes back.
	lab := harness.Start(t)
	if o := run(t, lab, "write", "first"); o != (operation{"done", true}) {
		t.Fatalf("control not established: a write before the pool is full: %+v", o)
	}
	if o := run(t, lab, "remove", "first"); !o.removed() {
		t.Fatalf("control not established: a removal before the pool is full: %+v", o)
	}
	names := []string{}
	for i := range quota + 3 {
		names = append(names, fmt.Sprintf("object-%d", i))
	}
	if o := run(t, lab, "write", names...); o != (operation{"done", true}) {
		t.Fatalf("condition not established: the objects of the pool: %+v", o)
	}
	lab.Exec("ceph", "osd", "pool", "set-quota", "small", "max_objects", fmt.Sprint(quota))
	waitFull(t, lab)
	if o := run(t, lab, "write", "refused"); o != (operation{"timeout", false}) {
		t.Fatalf("control not established: a write to the full pool: %+v", o)
	}

	// When the client removes one of the objects.
	o := run(t, lab, "remove", names[0])

	// Then an affected version holds the removal back like the write, and a fixed
	// one removes the object. The pool is full in both cases.
	if !isFull(t, lab.Exec("ceph", "osd", "pool", "ls", "detail", "--format", "json")) {
		t.Fatal("condition not kept: the pool is no longer full")
	}
	lab.Report(judge(o))
}

// run writes or removes the objects.
func run(t *testing.T, lab *harness.Lab, action string, names ...string) operation {
	t.Helper()
	o := harness.Decode[operation](t, lab.Python(poolIO, append([]string{"small", action}, names...)...))
	t.Logf("%s %v: %+v", action, names, o)
	return o
}

// waitFull waits until the monitors report the pool as full.
func waitFull(t *testing.T, lab *harness.Lab) {
	t.Helper()
	_, err := harness.Poll(lab.Ctx, 2*time.Minute, 20*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "ceph", "osd", "pool", "ls", "detail", "--format", "json")
		if err != nil || code != 0 {
			return string(out), false, err
		}
		return string(out), isFull(t, string(out)), nil
	})
	if err != nil {
		t.Fatalf("condition not established: the pool is not full: %v", err)
	}
}

// isFull reports whether document, the detailed list of pools, has the flag for
// an exceeded quota on the pool.
func isFull(t *testing.T, document string) bool {
	t.Helper()
	var pools []struct {
		Name  string `json:"pool_name"`
		Flags string `json:"flags_names"`
	}
	if err := json.Unmarshal([]byte(document), &pools); err != nil {
		t.Fatalf("%v: %s", err, document)
	}
	for _, p := range pools {
		if p.Name == "small" {
			return fullQuota(p.Flags)
		}
	}
	return false
}
