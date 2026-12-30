package lc_expiry_versioning_suspended_test

import (
	"encoding/xml"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	plain     = "tc-plain"
	suspended = "tc-suspended"
	object    = "object"
)

const rule = `<LifecycleConfiguration><Rule><ID>expire</ID><Prefix></Prefix><Status>Enabled</Status><Expiration><Days>1</Days></Expiration></Rule></LifecycleConfiguration>`

// TestExpirationSuspended reports whether lifecycle leaves an expired object in a
// bucket whose versioning is suspended.
func TestExpirationSuspended(t *testing.T) {
	// Given a bucket that never had versioning and one with suspended versioning,
	// each with an object that was stored in this state and a rule that expires it
	// after a day.
	lab := harness.Start(t)
	lab.OwnBuckets(plain, suspended)
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, suspended, "Enabled")
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, suspended, "Suspended")
	for _, bucket := range []string{plain, suspended} {
		request(t, lab, http.MethodPut, bucket+"/"+object, "data")
		request(t, lab, http.MethodPut, bucket+"?lifecycle", rule)
		if s := read(t, lab, bucket); s != (state{Status: http.StatusOK, Listed: true, Stored: true}) {
			t.Fatalf("condition not established: the object in %s: %+v", bucket, s)
		}
	}

	// When lifecycle processes both buckets three times after the object expired.
	for range 3 {
		// setup.yaml shortens a day to two seconds.
		time.Sleep(4 * time.Second)
		for _, bucket := range []string{plain, suspended} {
			harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "lc", "process", "--bucket", bucket)
		}
	}

	// Then the object of the bucket without versioning is gone. In the other
	// bucket an affected version leaves it, and a fixed one removes it.
	lab.Report(judge(read(t, lab, plain), read(t, lab, suspended)))
}

func request(t *testing.T, lab *harness.Lab, method, path, data string) harness.S3Response {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", method, "/"+path, []byte(data), nil)
	harness.S3Require(t, r, http.StatusOK)
	return r
}

// read gets the object of bucket and looks for it in the list of the bucket and in
// the data pool.
func read(t *testing.T, lab *harness.Lab, bucket string) state {
	t.Helper()
	var list struct {
		Keys []string `xml:"Contents>Key"`
	}
	if err := xml.Unmarshal(request(t, lab, http.MethodGet, bucket, "").Body, &list); err != nil {
		t.Fatal(err)
	}
	s := state{
		Status: harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+object, nil, nil).Code,
		Listed: len(list.Keys) > 0,
		Stored: slices.Contains(strings.Fields(lab.Exec("rados", "--pool", "default.rgw.buckets.data", "ls")), marker(t, lab, bucket)+"_"+object),
	}
	t.Logf("%s: %+v", bucket, s)
	return s
}

// marker returns the prefix of the names that the objects of bucket have in the data
// pool.
func marker(t *testing.T, lab *harness.Lab, bucket string) string {
	t.Helper()
	type stats struct {
		Marker string `json:"marker"`
	}
	m := harness.Decode[stats](t, string(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "bucket", "stats", "--bucket", bucket))).Marker
	if m == "" {
		t.Fatalf("the bucket %s has no marker", bucket)
	}
	return m
}
