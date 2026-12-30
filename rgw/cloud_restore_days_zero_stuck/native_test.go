package cloud_restore_days_zero_stuck_test

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket       = "/tc-bucket"
	storageClass = "CLOUD"
	rule         = "<LifecycleConfiguration><Rule><ID>cloud</ID><Filter><Prefix></Prefix></Filter><Status>Enabled</Status><Transition><Days>1</Days><StorageClass>" + storageClass + "</StorageClass></Transition></Rule></LifecycleConfiguration>"
)

var payload = bytes.Repeat([]byte("ceph"), 1<<18)

// TestRestoreForZeroDays reports whether a request to restore an object for zero days
// prevents every later restore.
func TestRestoreForZeroDays(t *testing.T) {
	// Given two objects in a cloud tier, one of which can be restored.
	lab := harness.Start(t)
	addCloudClass(t, lab)
	lab.OwnBuckets(bucket[1:])
	for _, name := range []string{"/control", "/object"} {
		harness.S3Require(t, send(t, lab, http.MethodPut, name, payload), http.StatusOK)
	}
	moveObjects(t, lab, "/control", "/object")
	if status := restore(t, lab, "/control", 1); status != http.StatusAccepted {
		t.Fatalf("control not established: a restore for one day: status %d", status)
	}
	if !waitData(t, lab, "/control") {
		t.Fatal("control not established: the object is not restored")
	}

	// When the other object is to be restored for zero days, and later for one day.
	o := observation{ZeroDays: restore(t, lab, "/object", 0)}
	time.Sleep(20 * time.Second)
	o.OneDay = restore(t, lab, "/object", 1)
	o.Restored = waitData(t, lab, "/object")
	header := send(t, lab, http.MethodHead, "/object", nil).Headers.Get("X-Amz-Restore")
	o.Ongoing = strings.Contains(header, `ongoing-request="true"`)

	// Then the object stays in the cloud on an affected version, and is restored on a
	// fixed one.
	t.Logf("%+v, X-Amz-Restore: %q", o, header)
	lab.Report(judge(o))
}

// addCloudClass adds a storage class whose objects go to another bucket of the same
// gateway.
func addCloudClass(t *testing.T, lab *harness.Lab) {
	t.Helper()
	class := []string{"--placement-id", "default-placement", "--storage-class", storageClass}
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, append([]string{"zonegroup", "placement", "add", "--tier-type", "cloud-s3"}, class...)...)
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, append([]string{"zonegroup", "placement", "modify", "--tier-config",
		fmt.Sprintf("endpoint=http://127.0.0.1:7480,access_key=%s,secret=%s,target_path=tc-cloud,retain_head_object=true", lab.S3.AccessKey, lab.S3.SecretKey)}, class...)...)
	grace := 3 * time.Second
	if err := lab.Gateway.Stop(lab.Ctx, &grace); err != nil {
		t.Fatal(err)
	}
	if err := lab.Gateway.Start(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	lab.S3 = lab.S3Client(lab.Gateway)
}

// moveObjects waits until a lifecycle rule has moved the objects and deletes the rule.
func moveObjects(t *testing.T, lab *harness.Lab, names ...string) {
	t.Helper()
	harness.S3Require(t, send(t, lab, http.MethodPut, "?lifecycle", []byte(rule)), http.StatusOK)
	for _, name := range names {
		last, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(context.Context) (string, bool, error) {
			head := send(t, lab, http.MethodHead, name, nil)
			class := head.Headers.Get("X-Amz-Storage-Class")
			return fmt.Sprintf("status %d, storage class %q", head.Code, class), class == storageClass, nil
		})
		if err != nil {
			t.Fatalf("condition not established: the move of %s: %s: %v", name, last.Value, err)
		}
	}
	harness.S3Require(t, send(t, lab, http.MethodDelete, "?lifecycle", nil), http.StatusNoContent)
	for _, name := range names {
		if r := send(t, lab, http.MethodGet, name, nil); r.Code == http.StatusOK {
			t.Fatalf("condition not established: %s is still readable", name)
		}
	}
}

// restore asks for a copy of an object for some days and returns the status.
func restore(t *testing.T, lab *harness.Lab, name string, days int) int {
	t.Helper()
	r := send(t, lab, http.MethodPost, name+"?restore", fmt.Appendf(nil, "<RestoreRequest><Days>%d</Days></RestoreRequest>", days))
	t.Logf("restore %s for %d days: status %d %s", name, days, r.Code, harness.S3ErrorCode(r.Body))
	return r.Code
}

// waitData waits up to one minute until a read returns the data.
func waitData(t *testing.T, lab *harness.Lab, name string) bool {
	t.Helper()
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(context.Context) (int, bool, error) {
		r := send(t, lab, http.MethodGet, name, nil)
		return r.Code, r.Code == http.StatusOK && bytes.Equal(r.Body, payload), nil
	})
	t.Logf("read %s: status %d, %v", name, last.Value, err)
	return err == nil
}

func send(t *testing.T, lab *harness.Lab, method, path string, body []byte) harness.S3Response {
	t.Helper()
	sum := md5.Sum(body)
	return harness.S3Do(t, lab.Ctx, lab.S3, "s3", method, bucket+path, body, http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(sum[:])}})
}
