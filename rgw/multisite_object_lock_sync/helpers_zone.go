package multisite_object_lock_sync

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// zone is a zone of the realm with a client for its gateway.
type zone struct {
	lab    *harness.Lab
	name   string
	client harness.S3Client
}

func zoneOf(lab *harness.Lab, name string) zone {
	lab.T.Helper()
	return zone{lab: lab, name: name, client: lab.S3Client(lab.Zone(name).Gateway)}
}

// waitSynced waits until the destination has caught up with the source.
func waitSynced(lab *harness.Lab) {
	lab.T.Helper()
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "destination", "source"); err != nil {
		lab.T.Fatalf("condition not established: the destination has not caught up: %v", err)
	}
}

// do sends a request and returns the answer without stopping the test.
func (z zone) do(ctx context.Context, method, path string, payload []byte, headers http.Header) (int, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, z.client.Endpoint+path, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, err
	}
	for key, values := range headers {
		request.Header[key] = values
	}
	harness.S3Sign(request, z.client, payload, time.Now().UTC(), "s3")
	response, err := z.client.HTTP.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	return response.StatusCode, body, err
}

// put sends a PUT that must succeed.
func (z zone) put(path string, payload []byte, headers http.Header) {
	z.lab.T.Helper()
	status, body, err := z.do(z.lab.Ctx, http.MethodPut, path, payload, headers)
	if err != nil || status != http.StatusOK {
		z.lab.T.Fatalf("zone %s: PUT %s: status %d %s: %v", z.name, path, status, harness.S3ErrorCode(body), err)
	}
}

// deleteAtEnd deletes a bucket or an object after the test. The last one goes first.
func (z zone) deleteAtEnd(path string) {
	z.lab.T.Helper()
	z.lab.T.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if status, body, err := z.do(ctx, http.MethodDelete, path, nil, nil); err != nil || status != http.StatusNoContent {
			z.lab.T.Errorf("zone %s: DELETE %s: status %d %s: %v", z.name, path, status, harness.S3ErrorCode(body), err)
		}
	})
}

func (z zone) createBucket(name string, headers http.Header) {
	z.lab.T.Helper()
	z.put("/"+name, nil, headers)
	z.deleteAtEnd("/" + name)
}

// waitForBucket waits up to three minutes until the zone has the bucket.
func (z zone) waitForBucket(name string) {
	z.lab.T.Helper()
	seen, err := harness.Poll(z.lab.Ctx, 3*time.Minute, 20*time.Second, time.Second, func(ctx context.Context) (int, bool, error) {
		status, _, err := z.do(ctx, http.MethodHead, "/"+name, nil, nil)
		return status, err == nil && status == http.StatusOK, nil
	})
	if err != nil {
		z.lab.T.Fatalf("condition not established: the bucket %s has not reached the zone %s, last status %d: %v", name, z.name, seen.Value, err)
	}
}

// content is the content of an object.
func content(bucket, key string) []byte { return []byte("content of " + bucket + "/" + key + "\n") }

func (z zone) putObject(bucket, key string) {
	z.lab.T.Helper()
	z.put("/"+bucket+"/"+key, content(bucket, key), nil)
	z.deleteAtEnd("/" + bucket + "/" + key)
}

// waitForObject waits up to six minutes until the zone returns the content of the object.
func (z zone) waitForObject(bucket, key string) {
	z.lab.T.Helper()
	seen, err := harness.Poll(z.lab.Ctx, 6*time.Minute, 20*time.Second, 2*time.Second, func(ctx context.Context) (int, bool, error) {
		status, body, err := z.do(ctx, http.MethodGet, "/"+bucket+"/"+key, nil, nil)
		return status, err == nil && status == http.StatusOK && bytes.Equal(body, content(bucket, key)), nil
	})
	if err != nil {
		z.lab.T.Fatalf("condition not established: the object %s/%s has not reached the zone %s, last status %d: %v", bucket, key, z.name, seen.Value, err)
	}
}

// requireVersioning requires that the bucket has versioning, without which there is no
// object lock.
func (z zone) requireVersioning(bucket string) {
	z.lab.T.Helper()
	status, body, err := z.do(z.lab.Ctx, http.MethodGet, "/"+bucket+"?versioning", nil, nil)
	var versioning struct {
		XMLName xml.Name `xml:"VersioningConfiguration"`
		Status  string   `xml:"Status"`
	}
	if err != nil || status != http.StatusOK || xml.Unmarshal(body, &versioning) != nil || versioning.Status != "Enabled" {
		z.lab.T.Fatalf("condition not established: the bucket %s has no versioning in the zone %s: status %d, %q, %v", bucket, z.name, status, body, err)
	}
}

func (z zone) putLock(bucket string, config lockConfig) {
	z.lab.T.Helper()
	body := config.document()
	sum := md5.Sum(body)
	z.put("/"+bucket+"?object-lock", body, http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(sum[:])}})
}

func (z zone) readLock(ctx context.Context, bucket string) lockRead {
	return newLockRead(z.do(ctx, http.MethodGet, "/"+bucket+"?object-lock", nil, nil))
}

// pollLock reads the object lock configuration until it is the wanted one, at most for
// bound, and returns the last answer.
func (z zone) pollLock(bucket string, want lockConfig, bound time.Duration) lockRead {
	z.lab.T.Helper()
	seen, _ := harness.Poll(z.lab.Ctx, bound, 20*time.Second, 2*time.Second, func(ctx context.Context) (lockRead, bool, error) {
		read := z.readLock(ctx, bucket)
		return read, read.has(want), nil
	})
	z.lab.T.Logf("zone %s: %s after %s and %d reads: %+v", z.name, bucket, seen.Elapsed.Round(time.Millisecond), seen.Attempts, seen.Value)
	return seen.Value
}

func (z zone) requireLock(bucket string, want lockConfig) {
	z.lab.T.Helper()
	if read := z.readLock(z.lab.Ctx, bucket); !read.has(want) {
		z.lab.T.Fatalf("condition not established: the zone %s does not have %+v for %s: %+v", z.name, want, bucket, read)
	}
}

func (z zone) requireNoLock(bucket string) {
	z.lab.T.Helper()
	if read := z.readLock(z.lab.Ctx, bucket); !read.absent() {
		z.lab.T.Fatalf("control not established: the bucket %s without object lock in the zone %s: %+v", bucket, z.name, read)
	}
}

// logStoredLock logs whether the bucket instance metadata in the zone has an object lock
// configuration. This is the record that metadata sync transfers.
func (z zone) logStoredLock(bucket string) {
	z.lab.T.Helper()
	var stats struct {
		ID string `json:"id"`
	}
	out, err := z.lab.Realm.ZoneAdmin(z.lab.Ctx, z.name, "bucket", "stats", "--bucket", bucket)
	if err != nil || json.Unmarshal(out, &stats) != nil || stats.ID == "" {
		z.lab.T.Fatalf("zone %s: bucket stats of %s: %v", z.name, bucket, err)
	}
	var instance struct {
		Data struct {
			Info map[string]json.RawMessage `json:"bucket_info"`
		} `json:"data"`
	}
	out, err = z.lab.Realm.ZoneAdmin(z.lab.Ctx, z.name, "metadata", "get", "bucket.instance:"+bucket+":"+stats.ID)
	if err != nil || json.Unmarshal(out, &instance) != nil || len(instance.Data.Info) == 0 {
		z.lab.T.Fatalf("zone %s: metadata of the instance of %s: %v", z.name, bucket, err)
	}
	_, stored := instance.Data.Info["obj_lock"]
	z.lab.T.Logf("zone %s: the metadata of %s has obj_lock: %t", z.name, bucket, stored)
}
