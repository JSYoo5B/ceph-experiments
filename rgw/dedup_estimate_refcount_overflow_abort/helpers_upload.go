package dedup_estimate_refcount_overflow_abort

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "/tc-bucket"

// createBucket creates the bucket. It goes away with the cluster, because a removal of all
// objects takes minutes.
func createBucket(lab *harness.Lab) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
}

// uploadCopies creates the objects from first to last-1 with the same content.
func uploadCopies(lab *harness.Lab, first, last int) {
	lab.T.Helper()
	const workers = 32
	start := time.Now()
	ctx, cancel := context.WithCancelCause(lab.Ctx)
	defer cancel(nil)
	numbers := make(chan int)
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			for n := range numbers {
				if err := uploadOne(ctx, lab.S3, fmt.Sprintf("%s/%06d", bucket, n)); err != nil {
					cancel(err)
				}
			}
		})
	}
	for n := first; n < last && ctx.Err() == nil; n++ {
		numbers <- n
	}
	close(numbers)
	group.Wait()
	if err := context.Cause(ctx); err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%d objects after %s", last-first, time.Since(start).Round(time.Second))
}

// uploadOne creates an object as a multipart upload with one part. An estimate ignores other
// small objects.
func uploadOne(ctx context.Context, client harness.S3Client, path string) error {
	body, _, err := send(ctx, client, http.MethodPost, path+"?uploads", nil)
	if err != nil {
		return err
	}
	var started struct {
		ID string `xml:"UploadId"`
	}
	if err := xml.Unmarshal(body, &started); err != nil || started.ID == "" {
		return fmt.Errorf("the start of an upload has no ID: %w", errors.Join(err))
	}
	_, etag, err := send(ctx, client, http.MethodPut, path+"?partNumber=1&uploadId="+started.ID, []byte("ceph"))
	if err != nil {
		return err
	}
	_, _, err = send(ctx, client, http.MethodPost, path+"?uploadId="+started.ID,
		[]byte("<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>"+etag+"</ETag></Part></CompleteMultipartUpload>"))
	return err
}

// send sends a request that must succeed. Unlike harness.S3Do it works outside of the
// goroutine of the test.
func send(ctx context.Context, client harness.S3Client, method, path string, payload []byte) ([]byte, string, error) {
	request, err := http.NewRequestWithContext(ctx, method, client.Endpoint+path, bytes.NewReader(payload))
	if err != nil {
		return nil, "", err
	}
	harness.S3Sign(request, client, payload, time.Now().UTC(), "s3")
	response, err := client.HTTP.Do(request)
	if err != nil {
		return nil, "", err
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		return nil, "", err
	}
	if response.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("%s of an upload: status %d %s", method, response.StatusCode, harness.S3ErrorCode(body))
	}
	return body, response.Header.Get("ETag"), nil
}
