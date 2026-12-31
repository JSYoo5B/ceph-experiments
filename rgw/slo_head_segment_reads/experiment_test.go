package slo_head_segment_reads

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const segmentSize, segmentCount = 3 << 20, 3

type layoutCase struct {
	// store stores the payload in this layout, in buckets of its own.
	store func(*harness.Lab, client, []byte) object
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestHead asks for the length of an object with HEAD and looks at what the gateway reads from
// the OSD for it.
func TestHead(t *testing.T) {
	// The cases share the cluster: each has buckets of its own and only looks at the
	// operations during its own requests. None changes the cluster.
	lab := harness.Start(t)
	recordOperations(lab)
	client := newClient(lab)
	for name, c := range map[string]layoutCase{
		"an S3 object from one PUT": {
			store:                storeWithOnePut,
			reproducesOnAffected: false,
		},
		"an S3 object from two parts": {
			store:                storeInTwoParts,
			reproducesOnAffected: false,
		},
		"a dynamic large object of Swift": {
			store:                storeDynamicLargeObject,
			reproducesOnAffected: false,
		},
		"a static large object of Swift": {
			store:                storeStaticLargeObject,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testHead(lab.In(t), client, c) })
	}
}

func testHead(lab *harness.Lab, client client, c layoutCase) {
	// Given 9 MiB in this layout, a large object of Swift with three segments of 3 MiB. A full
	// GET returns the data, and the OSD shows that the gateway has read all of it. Nothing
	// else uses the data pool.
	payload := newPayload(segmentCount * segmentSize)
	object := c.store(lab, client, payload)
	osd := newObserver(lab)
	osd.requireIdle(lab)
	get := osd.during(lab, func() { requirePayload(lab.T, client.send(lab, http.MethodGet, object), payload) })
	requireFullRead(lab.T, get, object, len(payload))
	osd.requireIdle(lab)

	// When a client asks for the length with one plain HEAD.
	head := osd.during(lab, func() { requireLength(lab.T, client.send(lab, http.MethodHead, object), len(payload)) })
	osd.requireIdle(lab)

	// Then the gateway reads no data. The defect is reproduced if it reads every segment as
	// it does for the GET. The number of bytes that the OSD has returned must agree.
	if !c.reproducesOnAffected {
		requireOnlyMetadata(lab.T, head, object)
		return
	}
	requireKnownOperations(lab.T, head, object)
	switch {
	case head.readsAllOf(object.segments) && head.returnedBytes >= int64(len(payload)):
		lab.Reproduced("a HEAD of the static large object reads all data of every segment")
	case head.readsNothingOf(object.segments) && head.returnedBytes < segmentSize:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the HEAD neither reads all segments nor none of them, or the OSD returned another number of bytes: %+v", head)
	}
}
