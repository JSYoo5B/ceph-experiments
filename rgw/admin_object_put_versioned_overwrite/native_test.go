package admin_object_put_versioned_overwrite_test

import (
	"encoding/xml"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-versioned"

// TestAdminObjectPut reports whether an upload with radosgw-admin replaces the version of
// the upload before it.
func TestAdminObjectPut(t *testing.T) {
	// Given a bucket with versioning, in which three uploads with S3 give three versions.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	for _, data := range uploads {
		put(t, lab, "s3", data)
	}
	o := observation{S3: read(t, lab, "s3")}

	// When a key gets its first version with S3 and two more uploads with radosgw-admin.
	put(t, lab, "admin", uploads[0])
	adminPut(lab, uploads[1])
	o.Stored = read(t, lab, "admin")
	adminPut(lab, uploads[2])
	o.Admin = read(t, lab, "admin")

	// Then the last upload has replaced the one before it on an affected version, and a
	// fixed one has all three.
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

// adminPut uploads data with radosgw-admin. The command also exits with 0 if it cannot
// store the data, so only the versions show that it did.
func adminPut(lab *harness.Lab, data string) {
	lab.T.Helper()
	lab.Exec("sh", "-c", `printf %s "$1" | radosgw-admin object put --bucket "$2" --object admin`, "sh", data, bucket)
}

// put stores data with S3 as a new version.
func put(t *testing.T, lab *harness.Lab, key, data string) {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+key, []byte(data), nil)
	harness.S3Require(t, r, http.StatusOK)
	if id := r.Headers.Get("X-Amz-Version-Id"); id == "" || id == "null" {
		t.Fatalf("condition not established: the upload of %s has no version ID", key)
	}
}

// read returns all versions of a key, from the newest to the oldest.
func read(t *testing.T, lab *harness.Lab, key string) []version {
	t.Helper()
	get := func(path string) []byte {
		r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+path, nil, nil)
		harness.S3Require(t, r, http.StatusOK)
		return r.Body
	}
	var listing struct {
		Versions []struct {
			ID string `xml:"VersionId"`
		} `xml:"Version"`
	}
	if err := xml.Unmarshal(get("?prefix="+key+"&versions"), &listing); err != nil {
		t.Fatal(err)
	}
	var versions []version
	for _, v := range listing.Versions {
		versions = append(versions, version{Data: string(get("/" + key + "?versionId=" + v.ID)), Null: v.ID == "null"})
	}
	return versions
}
