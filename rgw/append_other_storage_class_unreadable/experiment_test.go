package append_other_storage_class_unreadable

import (
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type appendCase struct {
	object string
	// secondClass is the storage class that the second append names. Empty names none.
	secondClass string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestAppendOtherClass makes an object with two appends, of which the first one names no
// storage class.
func TestAppendOtherClass(t *testing.T) {
	// The cases share the cluster: each has an object of its own, and none changes the
	// cluster.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	for name, c := range map[string]appendCase{
		"the second append names no class": {
			object: "standard", secondClass: "",
			reproducesOnAffected: false,
		},
		"the second append names a class with another pool": {
			object: "mixed", secondClass: "COLD",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testAppend(lab.In(t), c) })
	}
}

func testAppend(lab *harness.Lab, c appendCase) {
	// Given an object that was made with an append of 1 MiB without a storage class.
	first, second := strings.Repeat("a", 1<<20), strings.Repeat("b", 1<<20)
	requireAppended(lab.T, appendAt(lab, c.object, 0, first, ""))

	// When another append of 1 MiB follows.
	requireAppended(lab.T, appendAt(lab, c.object, len(first), second, c.secondClass))
	logPools(lab, "default.rgw.buckets.data", "tc-append.cold.data")

	// Then a read returns both parts. The defect is reproduced if the gateway looks for the
	// second part in the wrong pool and cannot return it.
	got := read(lab, c.object)
	both := reply{Status: http.StatusOK, Body: first + second}
	if !c.reproducesOnAffected {
		requireReply(lab.T, got, both)
		return
	}
	switch {
	case got == both:
		lab.NotReproduced()
	case got.Status == http.StatusNotFound && !got.Lost:
		lab.Reproduced("the object with two storage classes cannot be found")
	case got.Status == http.StatusOK && strings.HasPrefix(first, got.Body):
		lab.Reproduced("the answer for the object with two storage classes ends before the second part")
	default:
		lab.T.Fatalf("the object with two storage classes failed in another way: %v", got)
	}
}
