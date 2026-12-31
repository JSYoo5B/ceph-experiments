package lc_dm_expiration_page_boundary

import (
	"encoding/xml"
	"net/http"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-lc-page"

func put(lab *harness.Lab, key, data string) {
	lab.T.Helper()
	request(lab, http.MethodPut, "/"+key, data, http.StatusOK)
}

// remove deletes a key, which only adds a delete marker.
func remove(lab *harness.Lab, key string) {
	lab.T.Helper()
	request(lab, http.MethodDelete, "/"+key, "", http.StatusNoContent)
}

// requireOneIndexShard requires that lifecycle reads the entries in the order of a listing.
// With more shards it reads one after the other.
func requireOneIndexShard(lab *harness.Lab) {
	lab.T.Helper()
	stats := harness.Decode[struct {
		Shards int `json:"num_shards"`
	}](lab.T, string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "bucket", "stats", "--bucket", bucket)))
	if stats.Shards != 1 {
		lab.T.Fatalf("condition not established: the bucket index has %d shards", stats.Shards)
	}
}

// runLifecycle gives the bucket a rule for all keys with the action and runs one pass.
func runLifecycle(lab *harness.Lab, action string) {
	lab.T.Helper()
	request(lab, http.MethodPut, "?lifecycle", "<LifecycleConfiguration><Rule><ID>markers</ID><Prefix></Prefix><Status>Enabled</Status>"+action+"</Rule></LifecycleConfiguration>", http.StatusOK)
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "lc", "process", "--bucket", bucket)
}

// entry is a version or a delete marker in the listing of the bucket.
type entry struct {
	Key    string
	Marker bool
}

func marker(key string) entry  { return entry{Key: key, Marker: true} }
func version(key string) entry { return entry{Key: key} }

// list returns all versions and markers of the bucket in their order.
func list(lab *harness.Lab) []entry {
	lab.T.Helper()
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
		if err := xml.Unmarshal(request(lab, http.MethodGet, query, "", http.StatusOK).Body, &got); err != nil {
			lab.T.Fatal(err)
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
	lab.T.Logf("%d entries that end with %v", len(entries), end(entries))
	return entries
}

// end returns the last entries, those that are not fillers.
func end(entries []entry) []entry { return entries[max(0, len(entries)-6):] }

// requireEntriesAfter requires that exactly the wanted entries follow the first n ones.
func requireEntriesAfter(t *testing.T, entries []entry, n int, want ...entry) {
	t.Helper()
	if len(entries) != n+len(want) || !slices.Equal(entries[n:], want) {
		t.Fatalf("condition not established: %d entries that end with %v, want %v after the first %d", len(entries), end(entries), want, n)
	}
}

func requirePresent(t *testing.T, entries []entry, e entry) {
	t.Helper()
	if !slices.Contains(entries, e) {
		t.Fatalf("control not established: the pass removed %+v", e)
	}
}

func requireAbsent(t *testing.T, entries []entry, e entry) {
	t.Helper()
	if slices.Contains(entries, e) {
		t.Fatalf("control not established: the pass kept %+v", e)
	}
}

// answer is the answer to a read of a key.
type answer struct {
	Status      int
	Error, Data string
}

var deleted = answer{Status: http.StatusNotFound, Error: "NoSuchKey"}

func requireDeleted(t *testing.T, a answer) {
	t.Helper()
	if a != deleted {
		t.Fatalf("control not established: the deleted key within the page: %+v", a)
	}
}

func read(lab *harness.Lab, key string) answer {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+key, nil, nil)
	a := answer{Status: r.Code, Data: string(r.Body)}
	if r.Code != http.StatusOK {
		a = answer{Status: r.Code, Error: harness.S3ErrorCode(r.Body)}
	}
	lab.T.Logf("read %s: %+v", key, a)
	return a
}

func request(lab *harness.Lab, method, suffix, body string, status int) harness.S3Response {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", method, "/"+bucket+suffix, []byte(body), nil)
	harness.S3Require(lab.T, r, status)
	return r
}
