package multipart_complete_overlap_gc_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
)

const (
	bucket          = "tc-bucket"
	indexPool       = "default.rgw.buckets.index"
	parts, partSize = 2, 5 << 20
	// lockTime outlasts the lock of a completion, which rgw_mp_lock_max_time in setup.yaml
	// limits.
	lockTime = 125 * time.Second
)

var content = harness.RBDPayload(parts*partSize, 1)

// TestOverlap reports whether a second completion of an upload deletes the data of the object.
func TestOverlap(t *testing.T) {
	// Given a gateway with the bucket index on an OSD of its own. An upload survives a pause
	// of this OSD during its completion.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	u := startUpload(t, lab, "without-pause")
	requireData(t, lab, u, <-u.send(t, lab, http.MethodPost, u.complete))
	osd := separate(t, lab, indexPool)
	u = startUpload(t, lab, "one-completion")
	requireData(t, lab, u, completeInPause(t, lab, osd, u, 1)[0])

	// When a client completes an upload again, while the first request still waits.
	u = startUpload(t, lab, "two-completions")
	statuses := completeInPause(t, lab, osd, u, 2)
	o := observation{First: statuses[0], Second: statuses[1]}
	o.Download, o.Right = u.download(t, lab)

	// Then the data is gone on an affected version, and is still there on a fixed one.
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

func requireData(t *testing.T, lab *harness.Lab, u upload, status int) {
	t.Helper()
	if code, right := u.download(t, lab); status != http.StatusOK || code != http.StatusOK || !right {
		t.Fatalf("control not established: %s: completion %d, download %d, right data %v", u.path, status, code, right)
	}
}

// completeInPause sends the completion count times while the OSD is paused, and returns the
// statuses after the pause.
func completeInPause(t *testing.T, lab *harness.Lab, osd *ceph.OSDContainer, u upload, count int) []int {
	t.Helper()
	pause, err := fault.Pause(lab.Ctx, lab.Cluster, osd.Container)
	if err != nil {
		t.Fatal(err)
	}
	var answers []<-chan int
	for range count {
		answers = append(answers, u.send(t, lab, http.MethodPost, u.complete))
		if len(answers) == 1 {
			time.Sleep(lockTime)
		}
	}
	// The second completion needs a moment to reach the paused OSD too.
	time.Sleep(3 * time.Second)
	first := len(answers[0])
	if err := pause.Resume(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	if first != 0 {
		t.Fatal("condition not established: the first completion ended during the pause")
	}
	var statuses []int
	for _, answer := range answers {
		statuses = append(statuses, <-answer)
	}
	return statuses
}

// separate puts a pool on the first OSD and every other pool on the second. It returns the
// first and keeps both up.
func separate(t *testing.T, lab *harness.Lab, alone string) *ceph.OSDContainer {
	t.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil || len(osds) != 2 {
		t.Fatalf("got %d OSDs, want 2: %v", len(osds), err)
	}
	for i, class := range []string{"tc-alone", "tc-other"} {
		name := fmt.Sprintf("osd.%d", osds[i].ID)
		lab.Exec("ceph", "osd", "crush", "rm-device-class", name)
		lab.Exec("ceph", "osd", "crush", "set-device-class", class, name)
		lab.Exec("ceph", "osd", "crush", "rule", "create-replicated", class, "default", "osd", class)
	}
	found := false
	for _, pool := range strings.Fields(lab.Exec("ceph", "osd", "pool", "ls")) {
		rule := "tc-other"
		if pool == alone {
			rule, found = "tc-alone", true
		}
		lab.Exec("ceph", "osd", "pool", "set", pool, "crush_rule", rule)
	}
	if !found {
		t.Fatalf("condition not established: there is no pool %s", alone)
	}
	lab.WaitClean(lab.Site)
	lab.Exec("ceph", "osd", "set", "nodown")
	return osds[0]
}

// upload is a multipart upload whose parts are all there.
type upload struct {
	path, id, complete string
}

// startUpload starts an upload and sends its parts.
func startUpload(t *testing.T, lab *harness.Lab, key string) upload {
	t.Helper()
	u := upload{path: "/" + bucket + "/" + key}
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPost, u.path+"?uploads=", nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	var started struct {
		UploadID string `xml:"UploadId"`
	}
	if err := xml.Unmarshal(r.Body, &started); err != nil || started.UploadID == "" {
		t.Fatalf("the start of an upload has no ID: %v", err)
	}
	u.id = started.UploadID
	var body strings.Builder
	for n := 1; n <= parts; n++ {
		r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, fmt.Sprintf("%s?partNumber=%d&uploadId=%s", u.path, n, u.id), content[(n-1)*partSize:n*partSize], nil)
		harness.S3Require(t, r, http.StatusOK)
		fmt.Fprintf(&body, "<Part><PartNumber>%d</PartNumber><ETag>%s</ETag></Part>", n, r.Headers.Get("ETag"))
	}
	u.complete = "<CompleteMultipartUpload>" + body.String() + "</CompleteMultipartUpload>"
	return u
}

// send sends a request for the upload in the background. The channel gets its status, or 0 if
// there is no answer.
func (u upload) send(t *testing.T, lab *harness.Lab, method, body string) <-chan int {
	status := make(chan int, 1)
	go func() {
		request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+u.path+"?uploadId="+u.id, strings.NewReader(body))
		if err != nil {
			t.Error(err)
			status <- 0
			return
		}
		harness.S3Sign(request, lab.S3, []byte(body), time.Now().UTC(), "s3")
		response, err := lab.S3.HTTP.Do(request)
		if err != nil {
			t.Logf("%s: %v", method, err)
			status <- 0
			return
		}
		answer, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		t.Logf("%s of the upload %s: status %d %s, %v", method, u.path, response.StatusCode, harness.S3ErrorCode(answer), err)
		status <- response.StatusCode
	}()
	return status
}

// download collects the garbage and returns whether the object has its content.
func (u upload) download(t *testing.T, lab *harness.Lab) (int, bool) {
	t.Helper()
	last, err := harness.Poll(lab.Ctx, 2*time.Minute, time.Minute, time.Second, func(context.Context) (int, bool, error) {
		harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "gc", "process", "--include-all")
		left := harness.Decode[[]any](t, string(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "gc", "list", "--include-all")))
		return len(left), len(left) == 0, nil
	})
	if err != nil {
		t.Fatalf("condition not established: %d entries left for the garbage collection: %v", last.Value, err)
	}
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodHead, u.path, nil, nil), http.StatusOK)
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, u.path, nil, nil)
	return r.Code, bytes.Equal(r.Body, content)
}
