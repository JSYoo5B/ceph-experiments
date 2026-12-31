package multipart_complete_ignores_if_none_match

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type uploadCase struct {
	key string
	// exists tells whether the key already has an object.
	exists    bool
	multipart bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestIfNoneMatch uploads an object with a header that forbids to replace another one.
func TestIfNoneMatch(t *testing.T) {
	// The cases share the cluster: each has a key of its own, and none changes the cluster.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	for name, c := range map[string]uploadCase{
		"a single request to an existing key": {
			key: "put", exists: true, multipart: false,
			reproducesOnAffected: false,
		},
		"a multipart upload to a new key": {
			key: "new", exists: false, multipart: true,
			reproducesOnAffected: false,
		},
		"a multipart upload to an existing key": {
			key: "object", exists: true, multipart: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testUpload(lab.In(t), c) })
	}
}

func testUpload(lab *harness.Lab, c uploadCase) {
	// Given a key with or without an object.
	const oldData, newData = "old data", "new data"
	path := "/" + bucket + "/" + c.key
	if c.exists {
		storeObject(lab, path, oldData)
	}

	// When an upload has the header If-None-Match, a multipart upload at its completion.
	createOnly := http.Header{"If-None-Match": {"*"}}
	var answer harness.S3Response
	if c.multipart {
		upload := harness.S3StartUpload(lab.T, lab.Ctx, lab.S3, path, nil)
		upload.Part(lab.T, []byte(newData), nil)
		answer = harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPost, upload.URL, upload.Completion(), createOnly)
	} else {
		answer = harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte(newData), createOnly)
	}
	got := newResult(answer, readObject(lab, path))

	// Then the upload is refused if the key has an object, which keeps its data. The defect
	// is reproduced if the upload replaces it.
	stored := result{Status: http.StatusOK, Data: newData}
	refused := result{Status: http.StatusPreconditionFailed, Error: "PreconditionFailed", Data: oldData}
	lab.T.Logf("%+v", got)
	if !c.reproducesOnAffected {
		want := stored
		if c.exists {
			want = refused
		}
		requireResult(lab.T, got, want)
		return
	}
	switch got {
	case stored:
		lab.Reproduced("the completion of a multipart upload replaces an object despite If-None-Match")
	case refused:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the completion neither replaces the object nor is refused: %+v", got)
	}
}
