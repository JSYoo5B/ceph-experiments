package admin_object_put_versioned_overwrite

import (
	"encoding/xml"
	"net/http"
	"path"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-versioned"

// version is a version of a key. Null tells whether it has the ID "null".
type version struct {
	Data string
	Null bool
}

func (v version) withNullID() version { return version{Data: v.Data, Null: true} }

// keyOf returns the key of the case, which is named after it.
func keyOf(t *testing.T) string { return path.Base(t.Name()) }

// putWithS3 stores data as a new version, which must have an ID of its own.
func putWithS3(lab *harness.Lab, key, data string) {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+key, []byte(data), nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	if id := r.Headers.Get("X-Amz-Version-Id"); id == "" || id == "null" {
		lab.T.Fatalf("condition not established: the upload of %s has no version ID", key)
	}
}

// putWithAdmin stores data with radosgw-admin. The command also exits with 0 if it cannot
// store the data, so only the versions show that it did.
func putWithAdmin(lab *harness.Lab, key, data string) {
	lab.T.Helper()
	lab.Exec("sh", "-c", `printf %s "$1" | radosgw-admin object put --bucket "$2" --object "$3"`, "sh", data, bucket, key)
}

// readVersions returns all versions of a key, from the newest to the oldest.
func readVersions(lab *harness.Lab, key string) []version {
	lab.T.Helper()
	get := func(path string) []byte {
		r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+path, nil, nil)
		harness.S3Require(lab.T, r, http.StatusOK)
		return r.Body
	}
	var listing struct {
		Versions []struct {
			ID string `xml:"VersionId"`
		} `xml:"Version"`
	}
	if err := xml.Unmarshal(get("?prefix="+key+"&versions"), &listing); err != nil {
		lab.T.Fatal(err)
	}
	var versions []version
	for _, v := range listing.Versions {
		versions = append(versions, version{Data: string(get("/" + key + "?versionId=" + v.ID)), Null: v.ID == "null"})
	}
	lab.T.Logf("the versions of %s: %+v", key, versions)
	return versions
}

func requireVersions(t *testing.T, got []version, want ...version) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("control not established: the versions are %+v, want %+v", got, want)
	}
}
