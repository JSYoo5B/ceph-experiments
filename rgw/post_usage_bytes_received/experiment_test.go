package post_usage_bytes_received

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type uploadCase struct {
	// upload returns the size of the request body.
	upload func(*harness.Lab, *uploader, []byte) int
	// user is also the name of its bucket, and category the name of the operation in the
	// usage log.
	user, category string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestUploadUsage uploads a file in one of two ways without an Authorization header and reads
// the usage log.
func TestUploadUsage(t *testing.T) {
	// The cases share the cluster: each has its own user and bucket, for which the usage log
	// has entries of their own.
	lab := harness.Start(t)
	for name, c := range map[string]uploadCase{
		"presigned PUT": {
			upload: uploadByPresignedPut, user: "tc-usage-put", category: categoryPut,
			reproducesOnAffected: false,
		},
		"browser form POST": {
			upload: uploadByFormPost, user: "tc-usage-post", category: categoryPost,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testUpload(t, lab.In(t), c) })
	}
}

func testUpload(t *testing.T, lab *harness.Lab, c uploadCase) {
	// Given a gateway that logs usage (setup.yaml), and a user with an empty bucket. The log
	// has the creation of the bucket and no upload.
	u := newUploader(lab, c.user)
	waitCreationLogged(lab, u)

	// When the user uploads 1 MiB, which is more than the fields of a form take.
	payload := randomData(t, 1<<20)
	sent := uint64(c.upload(lab, u, payload))
	requireStored(lab, u, payload)
	logged := waitUploadLogged(lab, u, c.category)
	requireOneSuccess(t, logged)

	// Then the log has the size of the file as the received bytes, or up to the whole form for
	// a form. The defect is reproduced if it has no received bytes.
	size := uint64(len(payload))
	if !c.reproducesOnAffected {
		requireReceived(t, logged, size)
		return
	}
	switch {
	case logged.Received == 0:
		lab.Reproduced("the usage log has 0 received bytes for the POST upload")
	case logged.Received >= size && logged.Received <= sent:
		lab.NotReproduced()
	default:
		t.Fatalf("the usage log has %d received bytes, neither zero nor between the file of %d and the request body of %d", logged.Received, size, sent)
	}
}
