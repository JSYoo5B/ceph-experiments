package unordered_listing_skips_entries

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func request(lab *harness.Lab, method, path, body string) harness.S3Response {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", method, path, []byte(body), nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	return r
}

// startUploads starts n multipart uploads, each of another key.
func startUploads(lab *harness.Lab, bucket string, n int) {
	lab.T.Helper()
	for i := range n {
		request(lab, http.MethodPost, fmt.Sprintf("/%s/upload-%04d?uploads=", bucket, i), "")
	}
}

// storeObjects stores n objects and returns their keys.
func storeObjects(lab *harness.Lab, bucket string, n int) []string {
	lab.T.Helper()
	var keys []string
	for i := range n {
		key := fmt.Sprintf("object-%04d", i)
		request(lab, http.MethodPut, "/"+bucket+"/"+key, "data")
		keys = append(keys, key)
	}
	return keys
}

// list follows the pages of a listing to the end and returns all keys.
func list(lab *harness.Lab, bucket string, unordered bool) []string {
	lab.T.Helper()
	var found []string
	query := url.Values{"list-type": {"2"}}
	if unordered {
		query.Set("allow-unordered", "true")
	}
	for pages := 1; ; pages++ {
		var page struct {
			XMLName   xml.Name `xml:"ListBucketResult"`
			Keys      []string `xml:"Contents>Key"`
			Truncated *bool    `xml:"IsTruncated"`
			Next      string   `xml:"NextContinuationToken"`
		}
		if err := xml.Unmarshal(request(lab, http.MethodGet, "/"+bucket+"?"+query.Encode(), "").Body, &page); err != nil {
			lab.T.Fatal(err)
		}
		if page.Truncated == nil {
			lab.T.Fatalf("page %d of %s does not say whether it is the last one", pages, bucket)
		}
		found = append(found, page.Keys...)
		if !*page.Truncated {
			lab.T.Logf("%s, unordered %t: %d keys in %d pages", bucket, unordered, len(found), pages)
			return found
		}
		if page.Next == "" || pages > 100 {
			lab.T.Fatalf("page %d of %s has the continuation token %q", pages, bucket, page.Next)
		}
		query.Set("continuation-token", page.Next)
	}
}

// compare returns the stored keys that listed misses, and the keys that it has too many times
// or that were not stored.
func compare(listed, stored []string) (missing, extra []string) {
	extra = slices.Clone(listed)
	for _, key := range stored {
		if i := slices.Index(extra, key); i >= 0 {
			extra = slices.Delete(extra, i, i+1)
		} else {
			missing = append(missing, key)
		}
	}
	return missing, extra
}

func requireComplete(t *testing.T, missing, extra []string) {
	t.Helper()
	if len(missing)+len(extra) > 0 {
		t.Fatalf("control not established: the listing misses %v and has %v in excess", missing, extra)
	}
}
