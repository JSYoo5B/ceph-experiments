package lc_expiry_versioning_suspended

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const object = "object"

func putObject(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	request(lab, http.MethodPut, bucket+"/"+object, "data")
}

// expireAfterDays gives the bucket a lifecycle rule that expires every object.
func expireAfterDays(lab *harness.Lab, bucket string, days int) {
	lab.T.Helper()
	request(lab, http.MethodPut, bucket+"?lifecycle", fmt.Sprintf(`<LifecycleConfiguration><Rule><ID>expire</ID><Prefix></Prefix><Status>Enabled</Status><Expiration><Days>%d</Days></Expiration></Rule></LifecycleConfiguration>`, days))
}

func request(lab *harness.Lab, method, path, data string) harness.S3Response {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", method, "/"+path, []byte(data), nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	return r
}

// state is the status of a GET of the object, whether the list of its bucket has
// it, and whether the data pool has its head object.
type state struct {
	Status         int
	Listed, Stored bool
}

var gone = state{Status: http.StatusNotFound}

// read gets the object of bucket and looks for it in the list of the bucket and in
// the data pool.
func read(lab *harness.Lab, bucket string) state {
	lab.T.Helper()
	var list struct {
		Keys []string `xml:"Contents>Key"`
	}
	if err := xml.Unmarshal(request(lab, http.MethodGet, bucket, "").Body, &list); err != nil {
		lab.T.Fatal(err)
	}
	s := state{
		Status: harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+object, nil, nil).Code,
		Listed: len(list.Keys) > 0,
		Stored: slices.Contains(strings.Fields(lab.Exec("rados", "--pool", "default.rgw.buckets.data", "ls")), marker(lab, bucket)+"_"+object),
	}
	lab.T.Logf("%s: %+v", bucket, s)
	return s
}

// marker returns the prefix of the names that the objects of bucket have in the data
// pool.
func marker(lab *harness.Lab, bucket string) string {
	lab.T.Helper()
	type stats struct {
		Marker string `json:"marker"`
	}
	m := harness.Decode[stats](lab.T, string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "bucket", "stats", "--bucket", bucket))).Marker
	if m == "" {
		lab.T.Fatalf("the bucket %s has no marker", bucket)
	}
	return m
}

func requireStored(t *testing.T, got state) {
	t.Helper()
	if want := (state{Status: http.StatusOK, Listed: true, Stored: true}); got != want {
		t.Fatalf("condition not established: the object before it expires: %+v, want %+v", got, want)
	}
}

func requireGone(t *testing.T, got state) {
	t.Helper()
	if got != gone {
		t.Fatalf("control not established: the expired object: %+v, want %+v", got, gone)
	}
}
