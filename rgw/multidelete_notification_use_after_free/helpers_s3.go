package multidelete_notification_use_after_free

import (
	"crypto/md5"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// reply is the answer to a request, or Lost if the connection ended before the whole answer
// arrived. Deleted is the number of objects that an answer to DeleteObjects reports as
// deleted.
type reply struct {
	Status  int
	Body    string
	Lost    bool
	Deleted int
}

// deleted reports whether DeleteObjects answered that it has removed count objects.
func (r reply) deleted(count int) bool {
	return !r.Lost && r.Status == http.StatusOK && r.Deleted == count
}

// round is one DeleteObjects request, the number of its events that reached the endpoint,
// and the gateway after it.
type round struct {
	Answer  reply
	Events  int
	Gateway gateway
}

// allComplete reports whether every request removed its objects and sent its events, and the
// gateway always went on.
func allComplete(rounds []round, objects, events int) bool {
	for _, r := range rounds {
		if !r.Answer.deleted(objects) || r.Events != events || !r.Gateway.Running || r.Gateway.Crash != "" {
			return false
		}
	}
	return true
}

func requireStatus(t *testing.T, r reply, status int) {
	t.Helper()
	if r.Lost || r.Status != status {
		t.Fatalf("got %+v, want status %d", r, status)
	}
}

func requireDeleted(t *testing.T, r reply, count int) {
	t.Helper()
	if !r.deleted(count) {
		t.Fatalf("control not established: DeleteObjects without notifications: %+v", r)
	}
}

// createBucket creates a bucket that goes with the cluster, because a crashed gateway cannot
// purge it.
func createBucket(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	requireStatus(lab.T, send(lab, "s3", http.MethodPut, bucket, "", nil), http.StatusOK)
}

// upload stores count objects with the names prefix-0, prefix-1 and so on.
func upload(lab *harness.Lab, bucket, prefix string, count int) {
	lab.T.Helper()
	for i := range count {
		requireStatus(lab.T, send(lab, "s3", http.MethodPut, fmt.Sprintf("%s/%s-%d", bucket, prefix, i), "data", nil), http.StatusOK)
	}
}

func removeObject(lab *harness.Lab, path string) {
	lab.T.Helper()
	requireStatus(lab.T, send(lab, "s3", http.MethodDelete, path, "", nil), http.StatusNoContent)
}

// deleteObjects removes the objects that upload stored with the prefix in one request.
func deleteObjects(lab *harness.Lab, bucket, prefix string, count int) reply {
	lab.T.Helper()
	var document strings.Builder
	document.WriteString("<Delete>")
	for i := range count {
		fmt.Fprintf(&document, "<Object><Key>%s-%d</Key></Object>", prefix, i)
	}
	document.WriteString("</Delete>")
	sum := md5.Sum([]byte(document.String()))
	r := send(lab, "s3", http.MethodPost, bucket+"?delete", document.String(), http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(sum[:])}})
	r.Deleted = strings.Count(r.Body, "<Deleted>")
	return r
}

// send signs and sends a request once. A connection that ends before the whole answer
// arrived is an observation, not a failure.
func send(lab *harness.Lab, service, method, path, body string, headers http.Header) reply {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+path, strings.NewReader(body))
	if err != nil {
		lab.T.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	harness.S3Sign(request, lab.S3, []byte(body), time.Now().UTC(), service)
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		lab.T.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		lab.T.Logf("%s %s: %v", method, path, err)
		return reply{Lost: true}
	}
	answer, err := io.ReadAll(response.Body)
	if closeErr := response.Body.Close(); err == nil && closeErr != nil {
		lab.T.Fatal(closeErr)
	}
	r := reply{Status: response.StatusCode, Body: string(answer), Lost: err != nil}
	lab.T.Logf("%s %s: status %d, complete %t", method, path, r.Status, !r.Lost)
	return r
}
