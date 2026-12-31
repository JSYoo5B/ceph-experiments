package post_object_policy_crash

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type formCase struct {
	bucketPolicy bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestFormUpload uploads an object as a signed HTML form.
func TestFormUpload(t *testing.T) {
	for name, c := range map[string]formCase{
		"the bucket has no policy": {
			bucketPolicy:         false,
			reproducesOnAffected: false,
		},
		"the bucket has a policy": {
			bucketPolicy:         true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testFormUpload(t, c) })
	}
}

func testFormUpload(t *testing.T, c formCase) {
	// Given a bucket that takes a PUT of its owner. The policy lets everybody read the
	// objects and does not concern uploads.
	lab := harness.Start(t)
	put(lab, "/"+bucket, "")
	if c.bucketPolicy {
		put(lab, "/"+bucket+"?policy", `{"Version":"2012-10-17","Statement":[
			{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"arn:aws:s3:::`+bucket+`/*"}]}`)
	}
	put(lab, "/"+bucket+"/from-put", "bytes of the request")

	// When the owner uploads another object with a form.
	upload := postForm(lab, "from-form", "bytes of the form")
	state := readGateway(lab, upload)
	object := get(lab, "from-form")

	// Then the bucket has the object. The defect is reproduced if the upload ends the
	// gateway with a segmentation fault.
	stored := reply{Status: http.StatusOK, Body: "bytes of the form"}
	if !c.reproducesOnAffected {
		requireStored(t, upload, state, object, stored)
		return
	}
	switch {
	case upload.Lost && object.Lost && state.segfaulted():
		lab.Reproduced("the gateway crashed with a segmentation fault and the upload got no answer")
	case upload.Status == http.StatusNoContent && state.healthy() && object == stored:
		lab.NotReproduced()
	default:
		t.Fatalf("the upload neither crashed the gateway nor stored the object: %+v, %+v, object %+v", upload, state, object)
	}
}
