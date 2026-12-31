package dot_keys_not_replicated

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "/tc-dots"

func createBucket(lab *harness.Lab, zone harness.S3Client) {
	lab.T.Helper()
	harness.S3Require(lab.T, request(lab, zone, http.MethodPut, bucket, nil), http.StatusOK)
}

// waitForSync waits until the zone has synced everything from the other one.
func waitForSync(lab *harness.Lab, zone, source string) {
	lab.T.Helper()
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, zone, source); err != nil {
		lab.T.Fatalf("condition not established: the zone %s does not sync: %v", zone, err)
	}
}

func upload(lab *harness.Lab, zone harness.S3Client, key string) {
	lab.T.Helper()
	harness.S3Require(lab.T, request(lab, zone, http.MethodPut, bucket+"/"+key, data(key)), http.StatusOK)
}

func data(key string) []byte { return []byte("data of " + key) }

func request(lab *harness.Lab, zone harness.S3Client, method, path string, body []byte) harness.S3Response {
	lab.T.Helper()
	return harness.S3Do(lab.T, lab.Ctx, zone, "s3", method, path, body, nil)
}

// objects has the status of a GET request for each object in a zone.
type objects struct {
	Dot, DotDot, Ordinary int
}

var (
	all          = objects{http.StatusOK, http.StatusOK, http.StatusOK}
	onlyOrdinary = objects{http.StatusNotFound, http.StatusNotFound, http.StatusOK}
)

func (o objects) hasAll() bool      { return o == all }
func (o objects) hasOrdinary() bool { return o.Ordinary == http.StatusOK }

// read gets the three objects from the zone. An object with other data fails the test.
func read(lab *harness.Lab, zone harness.S3Client) objects {
	lab.T.Helper()
	get := func(key string) int {
		r := request(lab, zone, http.MethodGet, bucket+"/"+key, nil)
		if r.Code == http.StatusOK && string(r.Body) != string(data(key)) {
			lab.T.Fatalf("the object %q has other data", key)
		}
		return r.Code
	}
	return objects{Dot: get("."), DotDot: get(".."), Ordinary: get("ordinary")}
}

// waitFor reads the objects until done or for bound and returns the last result.
func waitFor(lab *harness.Lab, zone harness.S3Client, bound time.Duration, done func(objects) bool) objects {
	lab.T.Helper()
	o := read(lab, zone)
	for deadline := time.Now().Add(bound); !done(o) && time.Now().Before(deadline); o = read(lab, zone) {
		time.Sleep(time.Second)
	}
	lab.T.Logf("the zone has %+v", o)
	return o
}

func requireAll(t *testing.T, o objects) {
	t.Helper()
	if !o.hasAll() {
		t.Fatalf("control not established: the first zone does not have all objects: %+v", o)
	}
}

func requireOrdinary(t *testing.T, o objects) {
	t.Helper()
	if !o.hasOrdinary() {
		t.Fatalf("control not established: the ordinary object does not arrive in the second zone: %+v", o)
	}
}
