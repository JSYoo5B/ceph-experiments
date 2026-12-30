package multisite_local_unlink_olh_epoch_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-bucket"

// TestDeletes reports whether deletes of old versions in one zone hide a newer version of the
// other zone.
func TestDeletes(t *testing.T) {
	// Given two objects with three versions in both zones, and a fourth one that the secondary
	// zone cannot get yet because its link is cut.
	lab := harness.Start(t)
	master, secondary := lab.S3Client(lab.Zone("master").Gateway), lab.S3Client(lab.Zone("secondary").Gateway)
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "secondary", "master"); err != nil {
		t.Fatal(err)
	}
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, master, "s3", http.MethodPut, "/"+bucket, nil, nil), http.StatusOK)
	harness.RGWSetVersioning(t, lab.Ctx, master, bucket, "Enabled")
	deleted, control := object{t: t, lab: lab, key: "deleted"}, object{t: t, lab: lab, key: "control"}
	for _, content := range []string{"1", "2", "3"} {
		deleted.upload(master, content)
		control.upload(master, content)
	}
	deleted.requireCurrent(secondary, "3")
	control.requireCurrent(secondary, "3")
	link, err := lab.Realm.InterruptZoneLink(lab.Ctx, "secondary")
	if err != nil {
		t.Fatal(err)
	}
	deleted.upload(master, "4")
	control.upload(master, "4")

	// When a client of the secondary zone deletes the two oldest versions of one object, and the
	// link comes back.
	deleted.remove(secondary, 0)
	deleted.remove(secondary, 1)
	if got := deleted.read(secondary, ""); got != "3" {
		t.Fatalf("condition not established: the secondary zone returns %q with a cut link, want version 3", got)
	}
	if err := link.Restore(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	deleted.requireVersion(secondary, 3, "4")
	control.requireVersion(secondary, 3, "4")
	control.requireCurrent(secondary, "4")
	control.requireCurrent(master, "4")

	// Then the secondary zone of an affected version still returns the third version, and that of
	// a fixed one returns the fourth.
	o := observation{Secondary: deleted.waitCurrent(secondary, "4", time.Minute), Master: deleted.read(master, "")}
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

// object is an object of the bucket with the IDs of its versions.
type object struct {
	t        *testing.T
	lab      *harness.Lab
	key      string
	versions []string
}

func (o *object) upload(client harness.S3Client, content string) {
	o.t.Helper()
	r := harness.S3Do(o.t, o.lab.Ctx, client, "s3", http.MethodPut, "/"+bucket+"/"+o.key, []byte(content), nil)
	harness.S3Require(o.t, r, http.StatusOK)
	id := r.Headers.Get("x-amz-version-id")
	if id == "" {
		o.t.Fatalf("condition not established: the upload of %s has no version", o.key)
	}
	o.versions = append(o.versions, id)
}

func (o *object) remove(client harness.S3Client, version int) {
	o.t.Helper()
	r := harness.S3Do(o.t, o.lab.Ctx, client, "s3", http.MethodDelete, "/"+bucket+"/"+o.key+"?versionId="+o.versions[version], nil, nil)
	harness.S3Require(o.t, r, http.StatusNoContent)
}

// read returns the content of a version, or of the current one without an ID. It returns
// nothing if the zone does not have it.
func (o *object) read(client harness.S3Client, version string) string {
	o.t.Helper()
	path := "/" + bucket + "/" + o.key
	if version != "" {
		path += "?versionId=" + version
	}
	r := harness.S3Do(o.t, o.lab.Ctx, client, "s3", http.MethodGet, path, nil, nil)
	harness.S3Require(o.t, r, http.StatusOK, http.StatusNotFound)
	if r.Code != http.StatusOK {
		return ""
	}
	return string(r.Body)
}

// waitCurrent waits for the content of the current version and returns the last one read.
func (o *object) waitCurrent(client harness.S3Client, want string, bound time.Duration) string {
	o.t.Helper()
	last, err := harness.Poll(o.lab.Ctx, bound, 30*time.Second, 2*time.Second, func(context.Context) (string, bool, error) {
		got := o.read(client, "")
		return got, got == want, nil
	})
	if err != nil {
		o.t.Logf("%s is not at version %s: %v", o.key, want, err)
	}
	return last.Value
}

func (o *object) requireCurrent(client harness.S3Client, want string) {
	o.t.Helper()
	if got := o.waitCurrent(client, want, 4*time.Minute); got != want {
		o.t.Fatalf("condition not established: %s returns version %q, want %s", o.key, got, want)
	}
}

func (o *object) requireVersion(client harness.S3Client, version int, want string) {
	o.t.Helper()
	last, err := harness.Poll(o.lab.Ctx, 4*time.Minute, 30*time.Second, 2*time.Second, func(context.Context) (string, bool, error) {
		got := o.read(client, o.versions[version])
		return got, got == want, nil
	})
	if err != nil {
		o.t.Fatalf("condition not established: version %s of %s did not arrive, got %q: %v", want, o.key, last.Value, err)
	}
}
