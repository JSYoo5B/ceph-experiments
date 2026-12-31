package multisite_local_unlink_olh_epoch

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
)

const bucket = "tc-bucket"

// createVersionedBucket creates the bucket once the secondary zone follows the master zone.
func createVersionedBucket(lab *harness.Lab, master harness.S3Client) {
	lab.T.Helper()
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "secondary", "master"); err != nil {
		lab.T.Fatal(err)
	}
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, master, "s3", http.MethodPut, "/"+bucket, nil, nil), http.StatusOK)
	harness.RGWSetVersioning(lab.T, lab.Ctx, master, bucket, "Enabled")
}

// cutLink cuts the link of the gateway of a zone to the other zone. Clients still reach the
// gateway.
func cutLink(lab *harness.Lab, zone string) *fault.NetworkInterruption {
	lab.T.Helper()
	link, err := lab.Realm.InterruptZoneLink(lab.Ctx, zone)
	if err != nil {
		lab.T.Fatal(err)
	}
	return link
}

func restoreLink(lab *harness.Lab, link *fault.NetworkInterruption) {
	lab.T.Helper()
	if err := link.Restore(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
}

// object is an object of the bucket. The versions count from 1, and the content of a version
// is its number.
type object struct {
	lab *harness.Lab
	key string
	// ids are the version IDs.
	ids []string
}

// upload adds the next version.
func (o *object) upload(zone harness.S3Client) {
	o.lab.T.Helper()
	content := strconv.Itoa(len(o.ids) + 1)
	r := harness.S3Do(o.lab.T, o.lab.Ctx, zone, "s3", http.MethodPut, "/"+bucket+"/"+o.key, []byte(content), nil)
	harness.S3Require(o.lab.T, r, http.StatusOK)
	id := r.Headers.Get("x-amz-version-id")
	if id == "" {
		o.lab.T.Fatalf("condition not established: the upload of %s has no version", o.key)
	}
	o.ids = append(o.ids, id)
}

func (o *object) remove(zone harness.S3Client, version int) {
	o.lab.T.Helper()
	r := harness.S3Do(o.lab.T, o.lab.Ctx, zone, "s3", http.MethodDelete, "/"+bucket+"/"+o.key+"?versionId="+o.ids[version-1], nil, nil)
	harness.S3Require(o.lab.T, r, http.StatusNoContent)
}

// get returns the content of the version with this ID, or of the current one without an ID.
// It returns nothing if the zone does not have it.
func (o *object) get(ctx context.Context, zone harness.S3Client, id string) (string, error) {
	path := "/" + bucket + "/" + o.key
	if id != "" {
		path += "?versionId=" + id
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, zone.Endpoint+path, nil)
	if err != nil {
		return "", err
	}
	harness.S3Sign(request, zone, nil, time.Now().UTC(), "s3")
	response, err := zone.HTTP.Do(request)
	if err != nil {
		return "", err
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	switch {
	case err != nil:
		return "", err
	case response.StatusCode == http.StatusNotFound:
		return "", nil
	case response.StatusCode != http.StatusOK:
		return "", fmt.Errorf("GET %s: status %d %s", path, response.StatusCode, harness.S3ErrorCode(body))
	}
	return string(body), nil
}

// current returns the current version, or nothing if the zone does not have the object.
func (o *object) current(zone harness.S3Client) string {
	o.lab.T.Helper()
	got, err := o.get(o.lab.Ctx, zone, "")
	if err != nil {
		o.lab.T.Fatal(err)
	}
	return got
}

func (o *object) requireCurrent(zone harness.S3Client, version int) {
	o.lab.T.Helper()
	if got := o.current(zone); got != strconv.Itoa(version) {
		o.lab.T.Fatalf("condition not established: the current version of %s is %q, want %d", o.key, got, version)
	}
}

// pollCurrent waits at most for bound until the version is the current one, and returns the
// last one that the zone returned.
func (o *object) pollCurrent(zone harness.S3Client, version int, bound time.Duration) string {
	o.lab.T.Helper()
	last, err := harness.Poll(o.lab.Ctx, bound, 30*time.Second, 2*time.Second, func(ctx context.Context) (string, bool, error) {
		got, err := o.get(ctx, zone, "")
		return got, err == nil && got == strconv.Itoa(version), err
	})
	if err != nil {
		o.lab.T.Logf("version %d of %s is not the current one, but %q: %v", version, o.key, last.Value, err)
	}
	return last.Value
}

// waitCurrent waits up to four minutes until the version is the current one.
func (o *object) waitCurrent(zone harness.S3Client, version int) {
	o.lab.T.Helper()
	if got := o.pollCurrent(zone, version, 4*time.Minute); got != strconv.Itoa(version) {
		o.lab.T.Fatalf("condition not established: the current version of %s is %q, want %d", o.key, got, version)
	}
}

// waitVersion waits until the zone has the version.
func (o *object) waitVersion(zone harness.S3Client, version int) {
	o.lab.T.Helper()
	o.waitContent(zone, version, strconv.Itoa(version))
}

// waitNoVersion waits until the zone does not have the version.
func (o *object) waitNoVersion(zone harness.S3Client, version int) {
	o.lab.T.Helper()
	o.waitContent(zone, version, "")
}

func (o *object) waitContent(zone harness.S3Client, version int, want string) {
	o.lab.T.Helper()
	last, err := harness.Poll(o.lab.Ctx, 4*time.Minute, 30*time.Second, 2*time.Second, func(ctx context.Context) (string, bool, error) {
		got, err := o.get(ctx, zone, o.ids[version-1])
		return got, err == nil && got == want, err
	})
	if err != nil {
		o.lab.T.Fatalf("condition not established: version %d of %s has the content %q, want %q: %v", version, o.key, last.Value, want, err)
	}
}
