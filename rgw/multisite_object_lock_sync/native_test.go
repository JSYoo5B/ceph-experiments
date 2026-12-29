package multisite_object_lock_sync_test

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
)

const (
	lockBucket    = "tc-lock"
	plainBucket   = "tc-plain"
	lockCanaryKey = "canary"
	// How long the destination zone is read for a configuration after the
	// metadata checkpoint.
	lockArrivalBound = 2 * time.Minute
)

// TestMultiClusterRGWBucketObjectLockSync reports whether a bucket's object
// lock configuration, applied in the metadata master zone, fails to reach the
// other zone of the realm through metadata sync.
func TestMultiClusterRGWBucketObjectLockSync(t *testing.T) {
	// Given two zones that sync, and in both of them a versioned bucket with
	// object lock but no retention rule and a bucket without object lock.
	lab := harness.Start(t)
	c := newLockCase(t, lab)
	c.createBuckets()
	c.waitBuckets()
	c.waitCanary()
	c.requireNoRule()

	// When the source, the metadata master, gets a default retention rule and,
	// once the destination has it, another rule that differs in mode and unit.
	rules := []lockRule{
		{"initial", lockConfig{Enabled: true, Mode: "GOVERNANCE", Days: 1}},
		{"update", lockConfig{Enabled: true, Mode: "COMPLIANCE", Years: 1}},
	}
	arrivals := c.applyInTurn(rules)

	// Then the destination of an affected version has no rule although later
	// metadata arrived, and a fixed one has each rule.
	lab.Report(judgeRules(rules, arrivals))
}

// lockCase is the realm with one S3 client per zone.
type lockCase struct {
	t       *testing.T
	ctx     context.Context
	realm   *multisite.Fixture
	clients map[string]harness.S3Client
	// made lists the buckets whose creation the source answered with 200, in
	// order; the cleanup deletes exactly these.
	made []string
}

func newLockCase(t *testing.T, lab *harness.Lab) *lockCase {
	t.Helper()
	c := &lockCase{t: t, ctx: lab.Ctx, realm: lab.Realm, clients: map[string]harness.S3Client{}}
	for _, zone := range []string{"source", "destination"} {
		c.clients[zone] = lab.S3Client(lab.Zone(zone).Gateway)
	}
	return c
}

// createBuckets creates both buckets in the source. The cleanup is registered
// before the first one and deletes the buckets whose creation succeeded, the
// checkpoints' markers included.
func (c *lockCase) createBuckets() {
	c.t.Helper()
	c.t.Cleanup(c.cleanup)
	c.createBucket(lockBucket, http.Header{"X-Amz-Bucket-Object-Lock-Enabled": {"true"}})
	c.createBucket(plainBucket, nil)
}

// waitBuckets waits until both buckets exist in the destination.
func (c *lockCase) waitBuckets() {
	c.t.Helper()
	if _, err := c.realm.WaitSyncReady(c.ctx, "destination", "source"); err != nil {
		c.t.Fatalf("condition not established: the destination's sync did not become ready: %v", err)
	}
	for _, bucket := range []string{lockBucket, plainBucket} {
		seen, err := harness.Poll(c.ctx, 3*time.Minute, 20*time.Second, time.Second, func(probe context.Context) (int, bool, error) {
			code, _, err := c.do(probe, "destination", http.MethodHead, "/"+bucket, nil, nil)
			return code, err == nil && code == http.StatusOK, nil
		})
		if err != nil {
			c.t.Fatalf("condition not established: bucket %s did not reach the destination (last status %d): %v", bucket, seen.Value, err)
		}
	}
}

// waitCanary waits until an object of the bucket without object lock reaches
// the destination with its bytes.
func (c *lockCase) waitCanary() {
	c.t.Helper()
	canary := []byte("written to the source before any object lock configuration\n")
	c.must("source", http.MethodPut, "/"+plainBucket+"/"+lockCanaryKey, canary, nil, http.StatusOK)
	arrived, err := harness.Poll(c.ctx, 6*time.Minute, 20*time.Second, 2*time.Second, func(probe context.Context) (int, bool, error) {
		code, body, err := c.do(probe, "destination", http.MethodGet, "/"+plainBucket+"/"+lockCanaryKey, nil, nil)
		return code, err == nil && code == http.StatusOK && bytes.Equal(body, canary), nil
	})
	c.t.Logf("RGW_LOCK canary bucket=%s status-in-destination=%d after=%s", plainBucket, arrived.Value, arrived.Elapsed.Round(time.Millisecond))
	if err != nil {
		c.t.Fatalf("condition not established: the canary object did not reach the destination with its bytes (last status %d): %v", arrived.Value, err)
	}
}

// requireNoRule requires that the bucket created with object lock answers
// "enabled, no rule" and enabled versioning in the source, where it was
// created. Object lock requires versioning. The destination's answers are
// recorded.
func (c *lockCase) requireNoRule() {
	c.t.Helper()
	before := c.read(c.ctx, "source", lockBucket)
	c.t.Logf("RGW_LOCK read step=created %s", before)
	if !before.has(lockConfig{Enabled: true}) {
		c.t.Fatalf("condition not established: the bucket created with object lock does not answer an enabled configuration without a rule in the source: %s", before)
	}
	c.t.Logf("RGW_LOCK raw step=created zone=source bucket=%s body=%s", lockBucket, before.Raw)
	created := c.read(c.ctx, "destination", lockBucket)
	c.t.Logf("RGW_LOCK read step=created %s", created)
	c.t.Logf("RGW_LOCK raw step=created zone=destination bucket=%s body=%s", lockBucket, created.Raw)
	for _, zone := range []string{"source", "destination"} {
		status, body, err := c.do(c.ctx, zone, http.MethodGet, "/"+lockBucket+"?versioning", nil, nil)
		c.t.Logf("RGW_LOCK versioning zone=%s bucket=%s status=%d error=%v body=%s", zone, lockBucket, status, err, rawBody(body))
		if err := checkVersioning(status, body, err); zone == "source" && err != nil {
			c.t.Fatal(err)
		}
	}
}

// applyInTurn propagates the rules one after another and returns the last read
// of each in the destination. It stops at a rule that does not arrive, because
// the next one would have nothing to replace there.
func (c *lockCase) applyInTurn(rules []lockRule) []lockRead {
	c.t.Helper()
	var arrivals []lockRead
	for i, rule := range rules {
		read := c.propagate(rule.Step, fmt.Sprintf("tc-lock-marker-%d", i+1), rule.Config)
		arrivals = append(arrivals, read)
		if !read.has(rule.Config) {
			c.t.Logf("RGW_LOCK step=%s: the configuration did not reach the destination; no later step runs", rule.Step)
			break
		}
	}
	return arrivals
}

// createBucket creates a bucket in the source, the metadata master, and records
// it for the cleanup.
func (c *lockCase) createBucket(name string, headers http.Header) {
	c.t.Helper()
	c.must("source", http.MethodPut, "/"+name, nil, headers, http.StatusOK)
	c.made = append(c.made, name)
}

// do sends one signed S3 request to a zone and returns the answer without
// stopping the test, so that it can be used in a probe.
func (c *lockCase) do(ctx context.Context, zone, method, path string, payload []byte, headers http.Header) (int, []byte, error) {
	client := c.clients[zone]
	request, err := http.NewRequestWithContext(ctx, method, client.Endpoint+path, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, err
	}
	for key, values := range headers {
		request.Header[key] = values
	}
	harness.S3Sign(request, client, payload, time.Now().UTC(), "s3")
	response, err := client.HTTP.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	return response.StatusCode, body, err
}

// must is do for a step that the case cannot continue without.
func (c *lockCase) must(zone, method, path string, payload []byte, headers http.Header, want int) []byte {
	c.t.Helper()
	status, body, err := c.do(c.ctx, zone, method, path, payload, headers)
	if err != nil || status != want {
		c.t.Fatalf("zone %s %s %s: status=%d code=%q error=%v, want %d", zone, method, path, status, harness.S3ErrorCode(body), err, want)
	}
	return body
}

// read is one GET ?object-lock of a bucket in a zone.
func (c *lockCase) read(ctx context.Context, zone, bucket string) lockRead {
	status, body, err := c.do(ctx, zone, http.MethodGet, "/"+bucket+"?object-lock", nil, nil)
	return observeLockRead(zone, bucket, status, body, err)
}

// stored reports whether the bucket instance metadata that a zone's
// radosgw-admin prints holds an object lock configuration. This is the
// record that metadata sync transfers between zones.
func (c *lockCase) stored(zone, bucket string) (id string, hasLock bool) {
	c.t.Helper()
	var stats struct {
		ID string `json:"id"`
	}
	out, err := c.realm.ZoneAdmin(c.ctx, zone, "bucket", "stats", "--bucket", bucket)
	if err != nil || json.Unmarshal(out, &stats) != nil || stats.ID == "" {
		c.t.Fatalf("zone %s: bucket stats %s: %v", zone, bucket, err)
	}
	var instance struct {
		Data struct {
			Info map[string]json.RawMessage `json:"bucket_info"`
		} `json:"data"`
	}
	out, err = c.realm.ZoneAdmin(c.ctx, zone, "metadata", "get", "bucket.instance:"+bucket+":"+stats.ID)
	if err != nil || json.Unmarshal(out, &instance) != nil || len(instance.Data.Info) == 0 {
		c.t.Fatalf("zone %s: metadata get of the instance of %s: %v", zone, bucket, err)
	}
	_, hasLock = instance.Data.Info["obj_lock"]
	return stats.ID, hasLock
}

// checkpoint waits until the destination reports its metadata caught up with
// the source's, and then until a marker bucket created in the source after the
// change under test exists in the destination: metadata written later than the
// change has arrived.
func (c *lockCase) checkpoint(step, marker string) {
	c.t.Helper()
	c.createBucket(marker, nil)
	status, err := c.realm.WaitSyncReady(c.ctx, "destination", "source")
	if err != nil {
		c.t.Fatalf("another fault: %s: the destination's sync did not become ready: %v", step, err)
	}
	seen, err := harness.Poll(c.ctx, 3*time.Minute, 20*time.Second, time.Second, func(probe context.Context) (int, bool, error) {
		code, _, err := c.do(probe, "destination", http.MethodHead, "/"+marker, nil, nil)
		if err != nil {
			return 0, false, nil
		}
		return code, code == http.StatusOK, nil
	})
	c.t.Logf("RGW_LOCK checkpoint step=%s metadata-caught-up=%t marker=%s marker-in-destination=%d after=%s", step, status.Metadata.CaughtUp, marker, seen.Value, seen.Elapsed.Round(time.Millisecond))
	if err != nil {
		c.t.Fatalf("another fault: %s: the marker bucket %s, created in the source after the configuration, did not reach the destination (last status %d): %v", step, marker, seen.Value, err)
	}
}

// propagate applies the configuration to the locked bucket in the source,
// requires the source to read it back, passes the metadata checkpoint and then
// reads the destination until it answers the same configuration or the bound
// ends. It returns the last read of the destination.
func (c *lockCase) propagate(step, marker string, want lockConfig) lockRead {
	c.t.Helper()
	body := want.document()
	sum := md5.Sum(body)
	c.must("source", http.MethodPut, "/"+lockBucket+"?object-lock", body, http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(sum[:])}}, http.StatusOK)
	source := c.read(c.ctx, "source", lockBucket)
	c.t.Logf("RGW_LOCK read step=%s %s", step, source)
	c.t.Logf("RGW_LOCK raw step=%s zone=source bucket=%s body=%s", step, lockBucket, source.Raw)
	if err := checkSource(source, want); err != nil {
		c.t.Fatal(err)
	}
	c.checkpoint(step, marker)
	seen, _ := harness.Poll(c.ctx, lockArrivalBound, 20*time.Second, 2*time.Second, func(probe context.Context) (lockRead, bool, error) {
		read := c.read(probe, "destination", lockBucket)
		return read, read.has(want), nil
	})
	c.t.Logf("RGW_LOCK read step=%s %s reads=%d after=%s", step, seen.Value, seen.Attempts, seen.Elapsed.Round(time.Millisecond))
	// The body of the last read only, not of every poll.
	c.t.Logf("RGW_LOCK raw step=%s zone=destination bucket=%s body=%s", step, lockBucket, seen.Value.Raw)
	for _, zone := range []string{"source", "destination"} {
		id, hasLock := c.stored(zone, lockBucket)
		c.t.Logf("RGW_LOCK stored step=%s zone=%s bucket=%s instance=%s metadata-has-obj_lock=%t", step, zone, lockBucket, id, hasLock)
	}
	// The control bucket and the source are read again after the wait, so
	// that the judgement compares answers of the same moment.
	for _, zone := range []string{"source", "destination"} {
		plain := c.read(c.ctx, zone, plainBucket)
		c.t.Logf("RGW_LOCK read step=%s %s", step, plain)
		if err := checkUnlocked(plain); err != nil {
			c.t.Fatal(err)
		}
	}
	if err := checkSource(c.read(c.ctx, "source", lockBucket), want); err != nil {
		c.t.Fatal(err)
	}
	return seen.Value
}

// cleanup deletes the canary and the buckets in the source, where they were
// created. The locked bucket never holds an object, so nothing retained is left
// behind.
func (c *lockCase) cleanup() {
	buckets := c.made
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	failed := false
	remove := func(path string, allowed ...int) {
		status, body, err := c.do(ctx, "source", http.MethodDelete, path, nil, nil)
		for _, code := range allowed {
			if err == nil && status == code {
				return
			}
		}
		c.t.Errorf("RGW_LOCK cleanup failed: delete %s: status=%d code=%q error=%v", path, status, harness.S3ErrorCode(body), err)
		failed = true
	}
	for _, bucket := range buckets {
		if bucket == plainBucket {
			// Deleting an object that was never written also answers 204.
			remove("/"+plainBucket+"/"+lockCanaryKey, http.StatusNoContent)
		}
		remove("/"+bucket, http.StatusNoContent)
	}
	c.t.Logf("RGW_LOCK cleanup buckets=%d failed=%t", len(buckets), failed)
}
