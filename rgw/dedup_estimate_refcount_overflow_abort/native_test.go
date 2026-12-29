package dedup_estimate_refcount_overflow_abort_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket    = "/tc-bucket"
	few, many = 1000, 66000
	workers   = 32
)

// TestEstimateOfManyCopies reports whether a gateway aborts when it counts more than
// 65535 copies of one object.
func TestEstimateOfManyCopies(t *testing.T) {
	// Given a gateway that can count 1000 copies, and a bucket with 66000.
	lab := harness.Start(t)
	// The cluster goes away with the bucket. A removal of all objects takes minutes.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	upload(t, lab, 0, few)
	if o := estimate(t, lab, few); !o.Ended || !o.Running || o.Duplicates == 0 {
		t.Fatalf("control not established: %+v", o)
	}
	upload(t, lab, few, many)

	// When the gateway counts all copies.
	o := estimate(t, lab, many)

	// Then an affected gateway aborts, and a fixed one ends the estimate.
	lab.Report(judge(o))
}

// upload creates the objects from first to last-1 with the same content.
func upload(t *testing.T, lab *harness.Lab, first, last int) {
	t.Helper()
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
		t.Fatal(err)
	}
	t.Logf("%d objects after %s", last-first, time.Since(start).Round(time.Second))
}

// uploadOne creates an object as a multipart upload with one part.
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

// estimate starts an estimate and waits until it has ended with all objects, or until the
// gateway has stopped.
func estimate(t *testing.T, lab *harness.Lab, objects int) observation {
	t.Helper()
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "dedup", "estimate")
	last, err := harness.Poll(lab.Ctx, 5*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (observation, bool, error) {
		state, err := lab.Gateway.State(ctx)
		if err != nil || !state.Running {
			return observation{}, true, err
		}
		stats := harness.Decode[statistics](t, lab.Exec("radosgw-admin", "dedup", "stats"))
		o := observation{Running: true, Ended: stats.Completed && stats.MD5.Main.Loaded == objects, Loaded: stats.MD5.Main.Loaded, Duplicates: stats.MD5.Main.Duplicates}
		return o, o.Ended, nil
	})
	o := last.Value
	t.Logf("estimate of %d objects: %+v, %v", objects, o, err)
	if !o.Running {
		logs, err := lab.Gateway.Logs(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			t.Fatal(err)
		}
		o.Crash = crashReport(string(log))
	}
	return o
}
