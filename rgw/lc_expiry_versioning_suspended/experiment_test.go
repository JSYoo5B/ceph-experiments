package lc_expiry_versioning_suspended

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type expirationCase struct {
	bucket string
	// versioning are the states that the bucket gets one after the other.
	versioning []string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestExpiration lets an object expire that was stored without a version ID.
func TestExpiration(t *testing.T) {
	// The cases share the cluster: each has a bucket of its own, and lifecycle only processes
	// the bucket of the case.
	lab := harness.Start(t)
	for name, c := range map[string]expirationCase{
		"the bucket never had versioning": {
			bucket: "tc-plain", versioning: nil,
			reproducesOnAffected: false,
		},
		"the versioning is suspended": {
			bucket: "tc-suspended", versioning: []string{"Enabled", "Suspended"},
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testExpiration(lab.In(t), c) })
	}
}

func testExpiration(lab *harness.Lab, c expirationCase) {
	// Given an object that was stored in this state of the bucket, and a rule that expires it
	// after a day, which lasts two seconds (setup.yaml).
	lab.OwnBuckets(c.bucket)
	for _, status := range c.versioning {
		harness.RGWSetVersioning(lab.T, lab.Ctx, lab.S3, c.bucket, status)
	}
	putObject(lab, c.bucket)
	expireAfterDays(lab, c.bucket, 1)
	requireStored(lab.T, read(lab, c.bucket))

	// When lifecycle processes the bucket three times after the object has expired.
	for range 3 {
		time.Sleep(4 * time.Second)
		harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "lc", "process", "--bucket", c.bucket)
	}

	// Then the object is gone. The defect is reproduced if the bucket still lists it and its
	// data is still stored. A GET may find it or not.
	got := read(lab, c.bucket)
	if !c.reproducesOnAffected {
		requireGone(lab.T, got)
		return
	}
	switch got {
	case state{Status: http.StatusOK, Listed: true, Stored: true}:
		lab.Reproduced("the expired object with suspended versioning is still listed and stored, and a GET has the status 200")
	case state{Status: http.StatusNotFound, Listed: true, Stored: true}:
		lab.Reproduced("the expired object with suspended versioning is still listed and stored, and a GET has the status 404")
	case gone:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the expired object is neither unchanged nor gone: %+v", got)
	}
}
