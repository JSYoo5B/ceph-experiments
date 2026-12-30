package head_write_timeout_deletes_tails_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
)

const (
	bucket             = "/tc-bucket"
	headPool, tailPool = "default.rgw.buckets.data", "tc-tails"
)

// TestHeadWriteTimeout reports whether the gateway deletes the data of an object
// whose last write ran into a timeout and took effect later.
func TestHeadWriteTimeout(t *testing.T) {
	// Given a gateway whose operations have a timeout, and an OSD that has only head
	// objects. The data of an upload is in tail objects on the other OSD.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket[1:])
	payload := bytes.Repeat([]byte("ceph"), size/4)
	if status := upload(t, lab, "/first", payload); status != http.StatusOK {
		t.Fatalf("condition not established: the first upload: %d", status)
	}
	headOSD := separate(t, lab)
	if status := upload(t, lab, "/control", payload); status != http.StatusOK {
		t.Fatalf("control not established: the upload: %d", status)
	}
	if o := read(t, lab, "/control", payload); o != whole {
		t.Fatalf("control not established: the object: %+v", o)
	}
	waitObjects(t, lab, headPool, "_control", 1)
	waitObjects(t, lab, tailPool, "_control", 0)

	// When the OSD with the heads stops for longer than the timeout during an upload,
	// and then does the write that it has got.
	pause, err := fault.Pause(lab.Ctx, lab.Cluster, headOSD.Container)
	if err != nil {
		t.Fatal(err)
	}
	status := upload(t, lab, "/late", payload)
	if err := pause.Resume(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusRequestTimeout {
		t.Fatalf("condition not established: the upload during the pause: %d", status)
	}
	waitObjects(t, lab, headPool, "_late", 1)

	// Then an affected gateway has deleted the tail objects, and the object cannot
	// be read, and a fixed one leaves them.
	lab.Report(judge(read(t, lab, "/late", payload)))
}

// separate puts the pool of the head objects on one OSD and every other pool on the other
// one. It returns the first and keeps both up.
func separate(t *testing.T, lab *harness.Lab) *ceph.OSDContainer {
	t.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil || len(osds) != 2 {
		t.Fatalf("got %d OSDs, want 2: %v", len(osds), err)
	}
	for i, class := range []string{"tc-heads", "tc-other"} {
		name := fmt.Sprintf("osd.%d", osds[i].ID)
		lab.Exec("ceph", "osd", "crush", "rm-device-class", name)
		lab.Exec("ceph", "osd", "crush", "set-device-class", class, name)
		lab.Exec("ceph", "osd", "crush", "rule", "create-replicated", class, "default", "osd", class)
	}
	for _, pool := range strings.Fields(lab.Exec("ceph", "osd", "pool", "ls")) {
		rule := "tc-other"
		if pool == headPool {
			rule = "tc-heads"
		}
		lab.Exec("ceph", "osd", "pool", "set", pool, "crush_rule", rule)
	}
	lab.WaitClean(lab.Site)
	lab.Exec("ceph", "osd", "set", "noout")
	lab.Exec("ceph", "osd", "set", "nodown")
	return osds[0]
}

// upload stores an object in the storage class COLD and returns the status of the answer.
func upload(t *testing.T, lab *harness.Lab, name string, payload []byte) int {
	t.Helper()
	start := time.Now()
	response := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+name, payload, http.Header{"X-Amz-Storage-Class": {"COLD"}})
	t.Logf("upload of %s: status %d after %s", name, response.Code, time.Since(start).Round(time.Second))
	return response.Code
}

// waitObjects waits until the pool has as many objects whose names end with suffix as it
// should have. If want is 0, it only needs objects that belong to other names.
func waitObjects(t *testing.T, lab *harness.Lab, pool, suffix string, want int) {
	t.Helper()
	names, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(ctx context.Context) ([]string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "rados", "--pool", pool, "ls")
		if err != nil || code != 0 {
			// The timeout also applies to rados, and an OSD needs a moment after a pause.
			return []string{string(out)}, false, err
		}
		all := strings.Fields(string(out))
		var names []string
		for _, name := range all {
			if strings.HasSuffix(name, suffix) {
				names = append(names, name)
			}
		}
		return all, len(names) == want && len(all) > 0, nil
	})
	if err != nil {
		t.Fatalf("condition not established: %d objects with %q in %s: %q: %v", want, suffix, pool, names.Value, err)
	}
}

// read reads an object. An answer that stops before its end fails the test.
func read(t *testing.T, lab *harness.Lab, name string, payload []byte) object {
	t.Helper()
	head := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodHead, bucket+name, nil, nil)
	get := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, bucket+name, nil, nil)
	o := object{Head: head.Code, Get: get.Code, Code: harness.S3ErrorCode(get.Body), Right: bytes.Equal(get.Body, payload)}
	t.Logf("read %s: %+v, %d bytes", name, o, len(get.Body))
	return o
}
