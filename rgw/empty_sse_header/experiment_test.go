package empty_sse_header

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type putCase struct {
	bucket string
	// overwrite makes the bucket versioned and the key exist before the request.
	overwrite bool
	// algorithm is the value of x-amz-server-side-encryption. Without one the request does
	// not have the header.
	algorithm []string
	refused   bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestPutWithEncryptionHeader stores an object with a request whose header for the server-side
// encryption is absent, invalid or empty.
func TestPutWithEncryptionHeader(t *testing.T) {
	// The cases share the cluster: each has a bucket of its own, and none changes the
	// cluster.
	lab := harness.Start(t)
	for name, c := range map[string]putCase{
		"no header": {
			bucket: "tc-sse-omitted", algorithm: nil, refused: false,
			reproducesOnAffected: false,
		},
		"an invalid algorithm": {
			bucket: "tc-sse-invalid", algorithm: []string{"AES-INVALID"}, refused: true,
			reproducesOnAffected: false,
		},
		"an empty header for a new key": {
			bucket: "tc-sse-empty", algorithm: []string{""}, refused: true,
			reproducesOnAffected: true,
		},
		"an empty header over a version": {
			bucket: "tc-sse-empty-versioned", overwrite: true, algorithm: []string{""}, refused: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testPut(lab.In(t), c) })
	}
}

func testPut(lab *harness.Lab, c putCase) {
	// Given a bucket without a default encryption, and a client that sends and signs the
	// header also if it is empty.
	requireHeaderSent(lab, c.algorithm)
	lab.OwnBuckets(c.bucket)
	requireNoDefaultEncryption(lab, c.bucket)
	if c.overwrite {
		harness.RGWSetVersioning(lab.T, lab.Ctx, lab.S3, c.bucket, "Enabled")
		putFirstVersion(lab, c.bucket, "seed bytes")
	}
	before := readKey(lab, c.bucket)

	// When an object is stored with the header.
	const data = "data of the request"
	answer := put(lab, c.bucket, data, c.algorithm)
	after := readKey(lab, c.bucket)

	// Then the gateway refuses an algorithm that does not exist, and an empty one is none.
	// The defect is reproduced if it stores the object without encryption instead, as it
	// does without the header.
	stored := answer.Status == http.StatusOK && answer.Encryption == "" && after.isPlainPut(before, data, answer.VersionID)
	refused := answer.Status == http.StatusBadRequest && answer.Code == "InvalidArgument" && after.equal(before)
	if !c.reproducesOnAffected {
		requireControl(lab.T, stored, refused, c.refused, answer)
		return
	}
	switch {
	case stored:
		lab.Reproduced("empty algorithm accepted and stored without SSE")
	case refused:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the object is neither stored without encryption nor refused as invalid: %+v, the key has %+v, before %+v", answer, after, before)
	}
}
