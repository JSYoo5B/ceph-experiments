package multisite_attr_change_on_secondary_not_synced_test

import (
	"context"
	"encoding/xml"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	first, second = "first", "second"
	bucket        = "tc-attributes"
)

// TestAttributeChangeOnSecondary reports whether changed tags and access rights of a
// replicated object do not reach the zone where the object was stored.
func TestAttributeChangeOnSecondary(t *testing.T) {
	// Given three public objects with a tag that both zones have. Two were stored in
	// the first zone and one in the second.
	lab := harness.Start(t)
	createBucket(t, lab, bucket)
	store(t, lab, first, "replica")
	store(t, lab, first, "stored-in-first")
	store(t, lab, second, "stored-in-second")
	for zone, keys := range map[string][]string{second: {"replica", "stored-in-first"}, first: {"stored-in-second"}} {
		for _, key := range keys {
			waitFor(t, lab, key+" reaches the zone "+zone, func() bool { return read(t, lab, zone, key) == initial })
		}
	}

	// When a replica in the second zone gets another tag and becomes private, and the
	// others are changed the same way in the zone where they were stored.
	change(t, lab, second, "replica")
	change(t, lab, first, "stored-in-first")
	change(t, lab, second, "stored-in-second")
	waitFor(t, lab, "the change in the first zone reaches the second", func() bool { return read(t, lab, second, "stored-in-first") == changed })
	waitFor(t, lab, "the change in the second zone reaches the first", func() bool { return read(t, lab, first, "stored-in-second") == changed })

	// Then the first zone of an affected version still has the old tag and access
	// rights of the replicated object, and that of a fixed one the new ones.
	for start := time.Now(); read(t, lab, first, "replica") != changed && time.Since(start) < time.Minute; {
		time.Sleep(time.Second)
	}
	o := observation{First: read(t, lab, first, "replica"), Second: read(t, lab, second, "replica")}
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

func store(t *testing.T, lab *harness.Lab, zone, key string) {
	t.Helper()
	harness.S3Require(t, do(t, lab, zone, http.MethodPut, "/"+bucket+"/"+key, "data", http.Header{"X-Amz-Acl": {"public-read"}, "X-Amz-Tagging": {"state=" + initial.Tag}}), http.StatusOK)
}

func change(t *testing.T, lab *harness.Lab, zone, key string) {
	t.Helper()
	tags := "<Tagging><TagSet><Tag><Key>state</Key><Value>" + changed.Tag + "</Value></Tag></TagSet></Tagging>"
	harness.S3Require(t, do(t, lab, zone, http.MethodPut, "/"+bucket+"/"+key+"?tagging", tags, nil), http.StatusOK)
	harness.S3Require(t, do(t, lab, zone, http.MethodPut, "/"+bucket+"/"+key+"?acl", "", http.Header{"X-Amz-Acl": {"private"}}), http.StatusOK)
}

// read returns the tag and the access rights of an object in a zone. They are empty if
// the zone does not have it.
func read(t *testing.T, lab *harness.Lab, zone, key string) attributes {
	t.Helper()
	tagging := do(t, lab, zone, http.MethodGet, "/"+bucket+"/"+key+"?tagging", "", nil)
	acl := do(t, lab, zone, http.MethodGet, "/"+bucket+"/"+key+"?acl", "", nil)
	if tagging.Code == http.StatusNotFound || acl.Code == http.StatusNotFound {
		return attributes{}
	}
	harness.S3Require(t, tagging, http.StatusOK)
	harness.S3Require(t, acl, http.StatusOK)
	var got struct {
		Value string `xml:"TagSet>Tag>Value"`
	}
	if err := xml.Unmarshal(tagging.Body, &got); err != nil {
		t.Fatal(err)
	}
	return attributes{Tag: got.Value, Public: strings.Contains(string(acl.Body), "http://acs.amazonaws.com/groups/global/AllUsers")}
}

// createBucket creates the bucket in the first zone and waits until the second one has
// it.
func createBucket(t *testing.T, lab *harness.Lab, bucket string) {
	t.Helper()
	harness.S3Require(t, do(t, lab, first, http.MethodPut, "/"+bucket, "", nil), http.StatusOK)
	waitFor(t, lab, "the second zone has the bucket "+bucket, func() bool {
		return do(t, lab, second, http.MethodHead, "/"+bucket, "", nil).Code == http.StatusOK
	})
}

func waitFor(t *testing.T, lab *harness.Lab, what string, done func() bool) {
	t.Helper()
	_, err := harness.Poll(lab.Ctx, 5*time.Minute, time.Minute, time.Second, func(context.Context) (bool, bool, error) {
		ok := done()
		return ok, ok, nil
	})
	if err != nil {
		t.Fatalf("control not established: %s: %v", what, err)
	}
}

func do(t *testing.T, lab *harness.Lab, zone, method, path, body string, headers http.Header) harness.S3Response {
	t.Helper()
	return harness.S3Do(t, lab.Ctx, lab.S3Client(lab.Zone(zone).Gateway), "s3", method, path, []byte(body), headers)
}
