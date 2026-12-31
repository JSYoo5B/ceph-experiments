package long_key_location_leaks_memory

import (
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type keyCase struct {
	key string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestLocation completes a multipart upload and looks at the address of the object in the
// answer.
func TestLocation(t *testing.T) {
	// The cases share the cluster: each has an object of its own, and none changes the
	// cluster.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	for name, c := range map[string]keyCase{
		"a short key": {
			key:                  "short",
			reproducesOnAffected: false,
		},
		"a key of 1020 characters": {
			key:                  strings.Repeat("k", 1020),
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testLocation(lab.In(t), c) })
	}
}

func testLocation(lab *harness.Lab, c keyCase) {
	// Given a multipart upload with one part.
	path := "/" + bucket + "/" + c.key
	address := lab.S3.Endpoint + path
	upload := harness.S3StartUpload(lab.T, lab.Ctx, lab.S3, path, nil)
	upload.Part(lab.T, []byte("data"), nil)

	// When it is completed.
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPost, upload.URL, upload.Completion(), nil)
	harness.S3Require(lab.T, r, http.StatusOK)

	// Then the answer has the address as its Location. The defect is reproduced if only the
	// characters that fit into the buffer of 1 KiB are right, and other memory follows them.
	const buffer = 1023
	got := compareLocation(string(r.Body), address)
	lab.T.Logf("the Location: %+v", got)
	if !c.reproducesOnAffected {
		requireRight(lab.T, got)
		return
	}
	requireLongerThan(lab.T, address, buffer)
	switch {
	case got.right():
		lab.NotReproduced()
	case got.Common == buffer && got.Got > buffer:
		lab.Reproduced("the address of a long key ends with other memory of the gateway")
	default:
		lab.T.Fatalf("the Location is wrong in another way: %+v", got)
	}
}
