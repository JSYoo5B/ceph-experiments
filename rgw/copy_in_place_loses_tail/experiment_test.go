package copy_in_place_loses_tail

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type copyCase struct {
	bucket string
	// target is the key that "object" is copied to.
	target  string
	headers http.Header
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestCopy copies a large object and runs the garbage collection.
func TestCopy(t *testing.T) {
	// The cases share the cluster: each has a bucket of its own, and the garbage collection
	// only removes what an object has given up.
	lab := harness.Start(t)
	for name, c := range map[string]copyCase{
		"to another key": {
			bucket: "tc-other-key", target: "copy",
			reproducesOnAffected: false,
		},
		"onto itself with a new content type": {
			bucket: "tc-itself", target: "object",
			headers:              http.Header{"X-Amz-Metadata-Directive": {"REPLACE"}, "Content-Type": {"text/plain"}},
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testCopy(lab.In(t), c) })
	}
}

func testCopy(lab *harness.Lab, c copyCase) {
	// Given an object of 10 MiB, which has the data behind its start in RADOS objects of
	// their own, and another object that nothing changes. The garbage collection leaves
	// both alone.
	lab.OwnBuckets(c.bucket)
	object, untouched, target := "/"+c.bucket+"/object", "/"+c.bucket+"/untouched", "/"+c.bucket+"/"+c.target
	put(lab, object, data, nil)
	tails := listTails(lab, c.bucket)
	put(lab, untouched, data, nil)
	collectGarbage(lab)
	requireComplete(lab, object)

	// When the object is copied and the garbage collection runs again.
	headers := http.Header{"X-Amz-Copy-Source": {object}}
	for name, values := range c.headers {
		headers[name] = values
	}
	put(lab, target, nil, headers)
	collectGarbage(lab)

	// Then the object and its copy have all data. The defect is reproduced if the RADOS
	// objects with the data are gone and a read stops after the start of the object.
	requireComplete(lab, untouched)
	if !c.reproducesOnAffected {
		requireComplete(lab, object)
		requireComplete(lab, target)
		return
	}
	got, left := read(lab, target), len(existing(lab, tails))
	switch {
	case got.cutShort() && left == 0:
		lab.Reproduced("a copy of an object onto itself destroys its data")
	case got == complete && left == len(tails):
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the object neither is complete nor lacks only its data: %+v, %d of %d RADOS objects are left", got, left, len(tails))
	}
}
