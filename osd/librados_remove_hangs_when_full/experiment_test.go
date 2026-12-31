package librados_remove_hangs_when_full

import (
	"fmt"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestRemoveWhenFull removes an object from a full pool with the default remove call of
// librados.
func TestRemoveWhenFull(t *testing.T) {
	// Given a client that can write and remove an object while the pool is not full.
	lab := harness.Start(t)
	requireAnswer(t, writeObject(lab, "first"))
	requireObject(lab, "first")
	requireAnswer(t, removeObject(lab, "first"))
	requireNoObject(lab, "first")
	// Eight objects exceed the quota of five, also after the removal of one. The pool then
	// holds writes back.
	for i := range 8 {
		requireAnswer(t, writeObject(lab, fmt.Sprintf("object-%d", i)))
	}
	requireObject(lab, "object-0")
	lab.Exec("ceph", "osd", "pool", "set-quota", pool, "max_objects", "5")
	waitFull(lab)
	requireNoAnswer(t, writeObject(lab, "refused"))
	requireNoObject(lab, "refused")

	// When the client removes one of the objects.
	answered := removeObject(lab, "object-0")

	// Then the object is gone, although the pool is still full. The defect is reproduced if
	// the pool holds the removal back like a write.
	requireFull(lab)
	exists := objectExists(lab, "object-0")
	switch {
	case !answered && exists:
		lab.Reproduced("the removal from the full pool got no answer and the object is still there")
	case answered && !exists:
		lab.NotReproduced()
	default:
		t.Fatalf("the removal neither hung nor removed the object: answered %t, the object exists %t", answered, exists)
	}
}
