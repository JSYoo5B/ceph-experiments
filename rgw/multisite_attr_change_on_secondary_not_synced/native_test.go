package multisite_attr_change_on_secondary_not_synced_test

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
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
	z := zones{first: lab.S3Client(lab.Zone(first).Gateway), second: lab.S3Client(lab.Zone(second).Gateway)}
	createBucket(t, lab, z, bucket)
	store(t, lab, z, first, "replica")
	store(t, lab, z, first, "stored-in-first")
	store(t, lab, z, second, "stored-in-second")
	for zone, keys := range map[string][]string{second: {"replica", "stored-in-first"}, first: {"stored-in-second"}} {
		for _, key := range keys {
			waitFor(t, lab, key+" reaches the zone "+zone, func(ctx context.Context) (bool, error) { return z.has(ctx, zone, key, initial) })
		}
	}

	// When a replica in the second zone gets another tag and becomes private, and the
	// others are changed the same way in the zone where they were stored.
	change(t, lab, z, second, "replica")
	change(t, lab, z, first, "stored-in-first")
	change(t, lab, z, second, "stored-in-second")
	waitFor(t, lab, "the change in the first zone reaches the second", func(ctx context.Context) (bool, error) { return z.has(ctx, second, "stored-in-first", changed) })
	waitFor(t, lab, "the change in the second zone reaches the first", func(ctx context.Context) (bool, error) { return z.has(ctx, first, "stored-in-second", changed) })

	// Then the first zone of an affected version still has the old tag and access
	// rights of the replicated object, and that of a fixed one the new ones.
	_, _ = harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (bool, bool, error) {
		ok, err := z.has(ctx, first, "replica", changed)
		return ok, ok && err == nil, nil
	})
	var o observation
	for zone, got := range map[string]*attributes{first: &o.First, second: &o.Second} {
		var err error
		if *got, err = z.read(lab.Ctx, zone, "replica"); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

func store(t *testing.T, lab *harness.Lab, z zones, zone, key string) {
	t.Helper()
	z.must(t, lab, zone, http.MethodPut, "/"+bucket+"/"+key, "data", http.Header{"X-Amz-Acl": {"public-read"}, "X-Amz-Tagging": {"state=" + initial.Tag}}, http.StatusOK)
}

func change(t *testing.T, lab *harness.Lab, z zones, zone, key string) {
	t.Helper()
	tags := "<Tagging><TagSet><Tag><Key>state</Key><Value>" + changed.Tag + "</Value></Tag></TagSet></Tagging>"
	z.must(t, lab, zone, http.MethodPut, "/"+bucket+"/"+key+"?tagging", tags, nil, http.StatusOK)
	z.must(t, lab, zone, http.MethodPut, "/"+bucket+"/"+key+"?acl", "", http.Header{"X-Amz-Acl": {"private"}}, http.StatusOK)
}

// read returns the tag and the access rights of an object in a zone. They are empty if
// the zone does not have it.
func (z zones) read(ctx context.Context, zone, key string) (attributes, error) {
	var documents [2]string
	for i, name := range []string{"tagging", "acl"} {
		code, body, err := z.do(ctx, zone, http.MethodGet, "/"+bucket+"/"+key+"?"+name, "", nil)
		switch {
		case err != nil:
			return attributes{}, err
		case code == http.StatusNotFound:
			return attributes{}, nil
		case code != http.StatusOK:
			return attributes{}, fmt.Errorf("the %s of %s in the zone %s: status %d %s", name, key, zone, code, harness.S3ErrorCode(body))
		}
		documents[i] = string(body)
	}
	var got struct {
		Value string `xml:"TagSet>Tag>Value"`
	}
	if err := xml.Unmarshal([]byte(documents[0]), &got); err != nil {
		return attributes{}, err
	}
	return attributes{Tag: got.Value, Public: strings.Contains(documents[1], "http://acs.amazonaws.com/groups/global/AllUsers")}, nil
}

func (z zones) has(ctx context.Context, zone, key string, want attributes) (bool, error) {
	got, err := z.read(ctx, zone, key)
	return got == want, err
}

// createBucket creates the bucket in the first zone and waits until the second one has
// it.
func createBucket(t *testing.T, lab *harness.Lab, z zones, bucket string) {
	t.Helper()
	z.must(t, lab, first, http.MethodPut, "/"+bucket, "", nil, http.StatusOK)
	waitFor(t, lab, "the second zone has the bucket "+bucket, func(ctx context.Context) (bool, error) {
		code, _, err := z.do(ctx, second, http.MethodHead, "/"+bucket, "", nil)
		return code == http.StatusOK, err
	})
}

// waitFor waits until done reports true. A request that fails counts as not ready.
func waitFor(t *testing.T, lab *harness.Lab, what string, done func(context.Context) (bool, error)) {
	t.Helper()
	var last error
	_, err := harness.Poll(lab.Ctx, 5*time.Minute, time.Minute, time.Second, func(ctx context.Context) (bool, bool, error) {
		ok, err := done(ctx)
		last = err
		return ok, ok && err == nil, nil
	})
	if err != nil {
		t.Fatalf("control not established: %s: %v (last request: %v)", what, err, last)
	}
}

// zones has a client for the gateway of each zone.
type zones map[string]harness.S3Client

// do sends a request to a zone. It does not end the test, so a probe can use it.
func (z zones) do(ctx context.Context, zone, method, path, body string, headers http.Header) (int, []byte, error) {
	client := z[zone]
	request, err := http.NewRequestWithContext(ctx, method, client.Endpoint+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	maps.Copy(request.Header, headers)
	harness.S3Sign(request, client, []byte(body), time.Now().UTC(), "s3")
	response, err := client.HTTP.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	got, err := io.ReadAll(response.Body)
	return response.StatusCode, got, err
}

// must sends a request that has to succeed with the status.
func (z zones) must(t *testing.T, lab *harness.Lab, zone, method, path, body string, headers http.Header, want int) {
	t.Helper()
	if code, got, err := z.do(lab.Ctx, zone, method, path, body, headers); err != nil || code != want {
		t.Fatalf("%s %s in the zone %s: status %d %s, %v, want %d", method, path, zone, code, harness.S3ErrorCode(got), err, want)
	}
}
