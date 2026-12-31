package suspended_copy_keeps_olh

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type copyCase struct {
	// suspendVersioning gives the bucket versioning for the first upload of the source and
	// suspends it before the second one.
	suspendVersioning bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestCopy reads the copy of an object after the deletion of its source.
func TestCopy(t *testing.T) {
	for name, c := range map[string]copyCase{
		"the bucket never had versioning": {
			suspendVersioning:    false,
			reproducesOnAffected: false,
		},
		"the versioning is suspended": {
			suspendVersioning:    true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testCopy(t, c) })
	}
}

func testCopy(t *testing.T, c copyCase) {
	// Given an object that was uploaded twice, and its copy in the same bucket. With
	// suspended versioning the first upload has made the source an object with versions.
	lab := harness.Start(t)
	put(lab, "/tc-bucket", "", nil)
	if c.suspendVersioning {
		harness.RGWSetVersioning(t, lab.Ctx, lab.S3, "tc-bucket", "Enabled")
	}
	put(lab, "/tc-bucket/source", "older bytes", nil)
	if c.suspendVersioning {
		harness.RGWSetVersioning(t, lab.Ctx, lab.S3, "tc-bucket", "Suspended")
	}
	put(lab, "/tc-bucket/source", data, nil)
	put(lab, "/tc-bucket/copy", "", http.Header{"X-Amz-Copy-Source": {"/tc-bucket/source"}})
	requireData(t, "the copy before the deletion of its source", get(lab, "/tc-bucket/copy"))

	// When the source is deleted.
	deleteObject(lab, "/tc-bucket/source")

	// Then the copy still has its data. The defect is reproduced if a GET follows the
	// attributes of the source to versions that are gone: the copy is missing or empty, or
	// the gateway aborts because it cannot decode an attribute.
	got := get(lab, "/tc-bucket/copy")
	after := readGateway(lab, got)
	if !c.reproducesOnAffected {
		requireData(t, "the copy in a bucket without versioning", got)
		return
	}
	switch {
	case got.Lost && !after.Running && decodeError.MatchString(after.Crash):
		lab.Reproduced("the gateway aborted on the attributes of the copy when it was read")
	case got.Status == http.StatusNotFound && !got.Lost && after.Running:
		lab.Reproduced("the copy is gone with its source")
	case got == reply{Status: http.StatusOK} && after.Running:
		lab.Reproduced("the copy is empty after its source was deleted")
	case got == complete && after.Running:
		lab.NotReproduced()
	default:
		t.Fatalf("the copy neither has its data nor is lost with its source: %+v, %+v", got, after)
	}
}
