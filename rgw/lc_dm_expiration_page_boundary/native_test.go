package lc_dm_expiration_page_boundary_test

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "tc-lc-page"
	data   = "deleted data"
	rules  = `<LifecycleConfiguration><Rule><ID>markers</ID><Prefix></Prefix><Status>Enabled</Status><Expiration><ExpiredObjectDeleteMarker>true</ExpiredObjectDeleteMarker></Expiration></Rule></LifecycleConfiguration>`
)

// TestDeleteMarkerAtPageEnd reports whether lifecycle removes a delete marker that
// hides an older version, if it is the last entry of a page.
func TestDeleteMarkerAtPageEnd(t *testing.T) {
	// Given a bucket in which the delete marker of "target" is entry 1000 and its
	// older version entry 1001. "middle" is also deleted, and "z-alone" has only a
	// marker.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	for i := range page - 3 {
		request(t, lab, http.MethodPut, fmt.Sprintf("/filler-%03d", i), "", http.StatusOK)
	}
	for _, key := range []string{"middle", "target"} {
		request(t, lab, http.MethodPut, "/"+key, data, http.StatusOK)
		request(t, lab, http.MethodDelete, "/"+key, "", http.StatusNoContent)
	}
	request(t, lab, http.MethodDelete, "/z-alone", "", http.StatusNoContent)
	before := list(t, lab)
	shards := harness.Decode[struct {
		Number int `json:"num_shards"`
	}](t, string(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "bucket", "stats", "--bucket", bucket))).Number

	// When one lifecycle pass removes the delete markers without other versions.
	request(t, lab, http.MethodPut, "?lifecycle", rules, http.StatusOK)
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "lc", "process", "--bucket", bucket)

	// Then an affected version has also removed the marker of "target", and its data
	// can be read again. A fixed one has kept it.
	o := observation{Shards: shards, Before: before, After: list(t, lab), Middle: read(t, lab, "/middle"), Target: read(t, lab, "/target")}
	t.Logf("shards: %d, before: %v, after: %v, middle: %+v, target: %+v", o.Shards, tail(o.Before), tail(o.After), o.Middle, o.Target)
	lab.Report(judge(o))
}

// list returns all versions and markers of the bucket in their order.
func list(t *testing.T, lab *harness.Lab) []entry {
	t.Helper()
	var entries []entry
	for query := "?versions"; query != ""; {
		var got struct {
			Truncated         bool   `xml:"IsTruncated"`
			NextKey           string `xml:"NextKeyMarker"`
			NextVersion       string `xml:"NextVersionIdMarker"`
			VersionsOrMarkers []struct {
				XMLName xml.Name
				Key     string `xml:"Key"`
			} `xml:",any"`
		}
		if err := xml.Unmarshal(request(t, lab, http.MethodGet, query, "", http.StatusOK).Body, &got); err != nil {
			t.Fatal(err)
		}
		for _, v := range got.VersionsOrMarkers {
			if v.XMLName.Local == "Version" || v.XMLName.Local == "DeleteMarker" {
				entries = append(entries, entry{v.Key, v.XMLName.Local == "DeleteMarker"})
			}
		}
		query = ""
		if got.Truncated {
			query = "?key-marker=" + got.NextKey + "&version-id-marker=" + got.NextVersion + "&versions"
		}
	}
	return entries
}

func read(t *testing.T, lab *harness.Lab, key string) answer {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+key, nil, nil)
	if r.Code != http.StatusOK {
		return answer{Status: r.Code, Error: harness.S3ErrorCode(r.Body)}
	}
	return answer{Status: r.Code, Data: string(r.Body)}
}

func request(t *testing.T, lab *harness.Lab, method, suffix, body string, status int) harness.S3Response {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", method, "/"+bucket+suffix, []byte(body), nil)
	harness.S3Require(t, r, status)
	return r
}
