package multi_delete_leaves_version_readable

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-versions"

// answer is the answer to a read of one version. Data is empty unless the read succeeded.
type answer struct {
	Status int
	Data   string
}

// putVersion stores a new version of the key and returns its ID.
func putVersion(lab *harness.Lab, key, data string) string {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+key, []byte(data), nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	id := r.Headers.Get("X-Amz-Version-Id")
	if id == "" {
		lab.T.Fatalf("the new version of %s has no ID", key)
	}
	return id
}

func getVersion(lab *harness.Lab, key, id string) answer {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+key+"?versionId="+url.QueryEscape(id), nil, nil)
	got := answer{Status: r.Code}
	if r.Code == http.StatusOK {
		got.Data = string(r.Body)
	}
	lab.T.Logf("GET %s, version %s: %+v %s", key, id, got, harness.S3ErrorCode(r.Body))
	return got
}

// deleteVersions sends one DeleteObjects request with the versions of the key in this order,
// each with its ID. It requires that the gateway reports all of them as deleted.
func deleteVersions(lab *harness.Lab, key string, ids map[string]string, versions []string) {
	lab.T.Helper()
	var document strings.Builder
	document.WriteString("<Delete>")
	for _, version := range versions {
		fmt.Fprintf(&document, "<Object><Key>%s</Key><VersionId>%s</VersionId></Object>", key, ids[version])
	}
	document.WriteString("</Delete>")
	sum := md5.Sum([]byte(document.String()))
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPost, "/"+bucket+"?delete", []byte(document.String()),
		http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(sum[:])}})
	harness.S3Require(lab.T, r, http.StatusOK)
	var result struct {
		Deleted []struct{ VersionId string }
		Error   []struct{ Code, VersionId string }
	}
	if err := xml.Unmarshal(r.Body, &result); err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("DeleteObjects: %+v", result)
	if len(result.Deleted) != len(versions) || len(result.Error) != 0 {
		lab.T.Fatalf("condition not established: the gateway does not report %d deleted versions: %+v", len(versions), result)
	}
}

// requireListed requires that the key has exactly these versions, the newest one first.
func requireListed(lab *harness.Lab, key string, ids ...string) {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"?versions&prefix="+url.QueryEscape(key), nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	var list struct {
		Version      []struct{ VersionId string }
		DeleteMarker []struct{ VersionId string }
	}
	if err := xml.Unmarshal(r.Body, &list); err != nil {
		lab.T.Fatal(err)
	}
	var got []string
	for _, v := range list.Version {
		got = append(got, v.VersionId)
	}
	if !slices.Equal(got, ids) || len(list.DeleteMarker) != 0 {
		lab.T.Fatalf("condition not established: %s has the versions %+v, want %q", key, list, ids)
	}
}

func requireAnswer(t *testing.T, got, want answer) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: the version has the answer %+v, want %+v", got, want)
	}
}
