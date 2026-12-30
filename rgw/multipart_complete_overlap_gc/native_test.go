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

// inProgress is in the answer to a completion that finds the lock of another one.
const inProgress = "This multipart completion is already in progress"

var content = harness.RBDPayload(parts*partSize, 1)

// TestOverlap reports whether a second completion of an upload deletes the data of the object.
func TestOverlap(t *testing.T) {
	// Given a gateway with the bucket index on an OSD of its own. An upload survives a pause
	// of this OSD during its completion.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	u := startUpload(t, lab, "without-pause")
	requireData(t, lab, u, (<-u.send(t, lab)).status)
	osd := separate(t, lab, indexPool)
	u = startUpload(t, lab, "one-completion")
	first, _, _ := completeInPause(t, lab, osd, u, false)
	requireData(t, lab, u, first.status)

	// When a client completes an upload again, while the first request still waits.
	u = startUpload(t, lab, "two-completions")
	first, second, early := completeInPause(t, lab, osd, u, true)
	o := observation{First: first.status, Second: second.status, Refused: early && strings.Contains(second.body, inProgress)}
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

// completeInPause completes an upload while the OSD is paused, and can do it again after the
// lock of the first completion has expired. It returns both answers, and whether the second one
// came during the pause.
func completeInPause(t *testing.T, lab *harness.Lab, osd *ceph.OSDContainer, u upload, again bool) (first, second answer, early bool) {
	t.Helper()
	pause, err := fault.Pause(lab.Ctx, lab.Cluster, osd.Container)
	if err != nil {
		t.Fatal(err)
	}
	firsts := u.send(t, lab)
	time.Sleep(lockTime)
	var seconds <-chan answer
	if again {
		seconds = u.send(t, lab)
		// A completion that gets the lock waits for the paused OSD, and another one is refused.
		select {
		case second = <-seconds:
			early = true
		case <-time.After(15 * time.Second):
		}
	}
	ended := len(firsts)
	if err := pause.Resume(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	if ended != 0 {
		t.Fatal("condition not established: the first completion ended during the pause")
	}
	if again && !early {
		second = <-seconds
	}
	return <-firsts, second, early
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

// answer is the answer to a request. The status is 0 if there is none.
type answer struct {
	status int
	body   string
}

// send sends the completion of the upload in the background.
func (u upload) send(t *testing.T, lab *harness.Lab) <-chan answer {
	answers := make(chan answer, 1)
	go func() {
		request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, lab.S3.Endpoint+u.path+"?uploadId="+u.id, strings.NewReader(u.complete))
		if err != nil {
			t.Error(err)
			answers <- answer{}
			return
		}
		harness.S3Sign(request, lab.S3, []byte(u.complete), time.Now().UTC(), "s3")
		response, err := lab.S3.HTTP.Do(request)
		if err != nil {
			t.Logf("the completion of %s: %v", u.path, err)
			answers <- answer{}
			return
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		t.Logf("the completion of %s: status %d, %v: %s", u.path, response.StatusCode, err, body)
		answers <- answer{response.StatusCode, string(body)}
	}()
	return answers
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
