package abort_during_complete_removes_tail_data_test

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
	dataPool        = "default.rgw.buckets.data"
	parts, partSize = 1, 5 << 20
	step            = 3 * time.Second
)

var content = harness.RBDPayload(parts*partSize, 1)

// TestAbort reports whether an abort deletes the data of an upload that is being completed.
func TestAbort(t *testing.T) {
	// Given a gateway with the data on an OSD of its own. An upload survives a pause of this
	// OSD during its completion.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	u := startUpload(t, lab, "without-pause")
	requireData(t, lab, u, <-u.send(t, lab, http.MethodPost, u.complete))
	osd := separate(t, lab, dataPool)
	u = startUpload(t, lab, "no-abort")
	complete, _ := completeInPause(t, lab, osd, u, false)
	requireData(t, lab, u, complete)

	// When a client aborts an upload while its completion waits for the write of the head.
	u = startUpload(t, lab, "abort")
	var o observation
	o.Complete, o.Abort = completeInPause(t, lab, osd, u, true)
	o.Download, o.Right = u.download(t, lab)

	// Then the data is gone on an affected version, and a fixed one refuses the abort.
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

func requireData(t *testing.T, lab *harness.Lab, u upload, status int) {
	t.Helper()
	if code, right := u.download(t, lab); status != http.StatusOK || code != http.StatusOK || !right {
		t.Fatalf("control not established: %s: completion %d, download %d, right data %v", u.path, status, code, right)
	}
}

// completeInPause completes an upload while the OSD is paused, and can abort it meanwhile. It
// returns the statuses of both requests.
func completeInPause(t *testing.T, lab *harness.Lab, osd *ceph.OSDContainer, u upload, abort bool) (int, int) {
	t.Helper()
	pause, err := fault.Pause(lab.Ctx, lab.Cluster, osd.Container)
	if err != nil {
		t.Fatal(err)
	}
	complete := u.send(t, lab, http.MethodPost, u.complete)
	time.Sleep(step)
	aborted, inTime := 0, true
	if abort {
		select {
		case aborted = <-u.send(t, lab, http.MethodDelete, ""):
		case <-time.After(30 * time.Second):
			inTime = false
		}
	}
	early := len(complete)
	if err := pause.Resume(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	if early != 0 || !inTime {
		t.Fatalf("condition not established: completions that ended during the pause: %d; the abort ended: %v", early, inTime)
	}
	return <-complete, aborted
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
	ctx, cancel := context.WithTimeout(lab.Ctx, 2*time.Minute)
	defer cancel()
	for left := []any{nil}; len(left) > 0; time.Sleep(time.Second) {
		_, err := lab.Gateway.Admin(ctx, "gc", "process", "--include-all")
		if err != nil {
			t.Fatalf("condition not established: %d entries left for the garbage collection: %v", len(left), err)
		}
		out, err := lab.Gateway.Admin(ctx, "gc", "list", "--include-all")
		if err != nil {
			t.Fatalf("condition not established: the list of the garbage collection: %v", err)
		}
		left = harness.Decode[[]any](t, string(out))
	}
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodHead, u.path, nil, nil), http.StatusOK)
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, u.path, nil, nil)
	return r.Code, bytes.Equal(r.Body, content)
}
