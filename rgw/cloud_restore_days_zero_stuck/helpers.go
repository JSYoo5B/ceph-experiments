package cloud_restore_days_zero_stuck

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
	bucket       = "tc-bucket"
	storageClass = "CLOUD"
	// rule moves every object of the bucket to the storage class.
	rule = "<LifecycleConfiguration><Rule><ID>cloud</ID><Filter><Prefix></Prefix></Filter><Status>Enabled</Status><Transition><Days>1</Days><StorageClass>" + storageClass + "</StorageClass></Transition></Rule></LifecycleConfiguration>"
)

var payload = bytes.Repeat([]byte("ceph"), 1<<18)

// addCloudClass adds a storage class whose objects go to another bucket of the same
// gateway, and restarts the gateway, which reads the classes when it starts.
func addCloudClass(lab *harness.Lab) {
	lab.T.Helper()
	class := []string{"--placement-id", "default-placement", "--storage-class", storageClass}
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, append([]string{"zonegroup", "placement", "add", "--tier-type", "cloud-s3"}, class...)...)
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, append([]string{"zonegroup", "placement", "modify", "--tier-config",
		fmt.Sprintf("endpoint=http://127.0.0.1:7480,access_key=%s,secret=%s,target_path=tc-cloud,retain_head_object=true", lab.S3.AccessKey, lab.S3.SecretKey)}, class...)...)
	grace := 3 * time.Second
	if err := lab.Gateway.Stop(lab.Ctx, &grace); err != nil {
		lab.T.Fatal(err)
	}
	if err := lab.Gateway.Start(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
	lab.S3 = lab.S3Client(lab.Gateway)
}

func upload(lab *harness.Lab, name string) {
	lab.T.Helper()
	harness.S3Require(lab.T, send(lab, http.MethodPut, "/"+name, payload), http.StatusOK)
}

// moveToCloud waits until a lifecycle rule has moved the objects and deletes the rule. Their
// data cannot be read any more.
func moveToCloud(lab *harness.Lab, names ...string) {
	lab.T.Helper()
	harness.S3Require(lab.T, send(lab, http.MethodPut, "?lifecycle", []byte(rule)), http.StatusOK)
	for _, name := range names {
		last, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(context.Context) (string, bool, error) {
			head := send(lab, http.MethodHead, "/"+name, nil)
			class := head.Headers.Get("X-Amz-Storage-Class")
			return fmt.Sprintf("status %d, storage class %q", head.Code, class), class == storageClass, nil
		})
		if err != nil {
			lab.T.Fatalf("condition not established: the move of %s: %s: %v", name, last.Value, err)
		}
	}
	harness.S3Require(lab.T, send(lab, http.MethodDelete, "?lifecycle", nil), http.StatusNoContent)
	for _, name := range names {
		if r := send(lab, http.MethodGet, "/"+name, nil); r.Code == http.StatusOK {
			lab.T.Fatalf("condition not established: %s is still readable", name)
		}
	}
}

// restore asks for a copy of an object for some days and returns the status of the answer.
func restore(lab *harness.Lab, name string, days int) int {
	lab.T.Helper()
	r := send(lab, http.MethodPost, "/"+name+"?restore", fmt.Appendf(nil, "<RestoreRequest><Days>%d</Days></RestoreRequest>", days))
	lab.T.Logf("restore %s for %d days: status %d %s", name, days, r.Code, harness.S3ErrorCode(r.Body))
	return r.Code
}

// waitForData waits up to one minute until a read returns the data, and tells whether one
// did.
func waitForData(lab *harness.Lab, name string) bool {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(context.Context) (int, bool, error) {
		r := send(lab, http.MethodGet, "/"+name, nil)
		return r.Code, r.Code == http.StatusOK && bytes.Equal(r.Body, payload), nil
	})
	lab.T.Logf("read %s: status %d, %v", name, last.Value, err)
	return err == nil
}

// isBeingRestored tells whether a HEAD request reports a restore that goes on.
func isBeingRestored(lab *harness.Lab, name string) bool {
	lab.T.Helper()
	header := send(lab, http.MethodHead, "/"+name, nil).Headers.Get("X-Amz-Restore")
	lab.T.Logf("HEAD %s: X-Amz-Restore: %q", name, header)
	return strings.Contains(header, `ongoing-request="true"`)
}

// send sends a request about the bucket. path starts with "/" for an object and with "?" for
// the bucket itself.
func send(lab *harness.Lab, method, path string, body []byte) harness.S3Response {
	lab.T.Helper()
	sum := md5.Sum(body)
	return harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", method, "/"+bucket+path, body, http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(sum[:])}})
}

func requireAccepted(t *testing.T, status int) {
	t.Helper()
	if status != http.StatusAccepted {
		t.Fatalf("control not established: a restore for one day has the status %d", status)
	}
}

func requireRestored(t *testing.T, restored bool) {
	t.Helper()
	if !restored {
		t.Fatal("control not established: a restore for one day does not bring the data back")
	}
}
