package single_part_multipart_read

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestReadOnlyPart reads objects by part number that were uploaded in a single part.
func TestReadOnlyPart(t *testing.T) {
	// Given two objects with a single part, which has one stripe of 4 MiB or three, and one
	// object with two parts. All can be read whole, and the last one also by part number.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	small := uploadParts(lab, "single-small", 64<<10)
	large := uploadParts(lab, "single-large", 9<<20)
	control := uploadParts(lab, "two-parts", 5<<20, 64<<10)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		requirePart(t, readPart(lab, method, control, 1), "2")
		requirePart(t, readPart(lab, method, control, 2), "2")
	}
	requireNoSuchPart(t, readPart(lab, http.MethodGet, control, 3))
	process := readProcess(lab)

	// When part 1 of the objects with a single part is read, with GET and then with HEAD. A
	// read gets 30 seconds. The gateway must go on, and it must refuse part 2. After a read
	// that does not end the object is not read again, because the request may still hold a
	// thread of the gateway.
	var answers []answer
	for _, object := range []object{small, large} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			got := readPart(lab, method, object, 1)
			answers = append(answers, got)
			requireSameProcess(lab, process)
			if !got.Ended {
				time.Sleep(3 * time.Second)
				requireSameProcess(lab, process)
				break
			}
			requireWhole(lab, object)
		}
		if answers[len(answers)-1].Ended {
			requireNoSuchPart(t, readPart(lab, http.MethodGet, object, 2))
		}
	}

	// Then every answer is the part, with a part count of 1. The defect is reproduced if a
	// read does not end or returns something else.
	switch {
	case slices.ContainsFunc(answers, func(a answer) bool { return !a.Ended }):
		lab.Reproduced("a read of the only part of an object does not end, while the gateway goes on")
	case slices.ContainsFunc(answers, func(a answer) bool { return !a.isPart("1") }):
		lab.Reproduced("a read of the only part of an object returns something else than the part")
	case len(answers) == 4:
		lab.NotReproduced()
	default:
		t.Fatalf("the reads are incomplete: %+v", answers)
	}
}
