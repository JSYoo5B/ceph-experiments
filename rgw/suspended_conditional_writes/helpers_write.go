package suspended_conditional_writes

import (
	"bytes"
	"context"
	"encoding/xml"
	"net/http"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// answer is the answer to a conditional write.
type answer struct {
	Status int
	Code   string
}

var (
	accepted  = answer{Status: http.StatusOK}
	refused   = answer{Status: http.StatusPreconditionFailed, Code: "PreconditionFailed"}
	noSuchKey = answer{Status: http.StatusNotFound, Code: "NoSuchKey"}
)

// sendFunc writes data to path with a condition.
type sendFunc func(lab *harness.Lab, path string, data []byte, condition http.Header) answer

func putObject(lab *harness.Lab, path string, data []byte, condition http.Header) answer {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, data, condition)
	return answer{Status: r.Code, Code: harness.S3ErrorCode(r.Body)}
}

// completeMultipart uploads data as the only part of a new upload and sends the
// condition with CompleteMultipartUpload. If this is refused, it aborts the
// upload, so no part outlives its write.
func completeMultipart(lab *harness.Lab, path string, data []byte, condition http.Header) answer {
	lab.T.Helper()
	u := harness.S3StartUpload(lab.T, lab.Ctx, lab.S3, path, nil)
	completed := false
	defer func() {
		if completed {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		abort := harness.S3Do(lab.T, ctx, lab.S3, "s3", http.MethodDelete, u.URL, nil, nil)
		harness.S3Require(lab.T, abort, http.StatusNoContent)
	}()
	u.Part(lab.T, data, nil)
	done := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPost, u.URL, u.Completion(), condition)
	if done.Code == http.StatusOK {
		// The answer can have an error in spite of the status 200.
		var result struct {
			XMLName xml.Name `xml:"CompleteMultipartUploadResult"`
		}
		if err := xml.Unmarshal(done.Body, &result); err != nil {
			lab.T.Fatalf("complete %s: %v", path, err)
		}
		completed = true
	}
	return answer{Status: done.Code, Code: harness.S3ErrorCode(done.Body)}
}

// requireCreatedOnce requires that If-None-Match lets a new key be created, but not a second
// time.
func requireCreatedOnce(lab *harness.Lab, path string, send sendFunc) {
	lab.T.Helper()
	condition := http.Header{"If-None-Match": {"*"}}
	created := send(lab, path, []byte("fresh"), condition)
	first := readObject(lab, path)
	again := send(lab, path, []byte("fresh duplicate"), condition)
	second := readObject(lab, path)
	if created != accepted || !bytes.Equal(first.Data, []byte("fresh")) || again != refused || !second.equal(first) {
		lab.T.Fatalf("control not established: the creation of %s has the answers %+v and %+v, and the objects %+v and %+v", path, created, again, first, second)
	}
}

// requireNoPendingUploads requires that no upload of the test is left in the bucket.
func requireNoPendingUploads(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, bucket+"?uploads", nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	var pending struct {
		XMLName     xml.Name `xml:"ListMultipartUploadsResult"`
		IsTruncated bool
		Uploads     []struct {
			Key string `xml:"Key"`
			ID  string `xml:"UploadId"`
		} `xml:"Upload"`
	}
	if err := xml.Unmarshal(r.Body, &pending); err != nil || pending.IsTruncated || len(pending.Uploads) != 0 {
		lab.T.Fatalf("pending uploads in %s: %+v (%v)", bucket, pending.Uploads, err)
	}
}
