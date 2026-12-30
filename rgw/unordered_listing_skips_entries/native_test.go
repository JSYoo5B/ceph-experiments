package unordered_listing_skips_entries_test

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	quiet, busy = "tc-quiet", "tc-busy"
	objects     = 800
	// The gateway reads 1100 entries at a time and skips the one after them. The
	// names decide the order of the entries, and with this number the skipped one
	// is an object. With 1200 it is an upload, which no listing shows.
	pendingUploads = 1300
)

// TestUnorderedListing reports whether an unordered listing leaves out objects of
// a bucket with many unfinished multipart uploads.
func TestUnorderedListing(t *testing.T) {
	// Given two buckets with 800 objects, one of them also with 1300 multipart
	// uploads that nobody finishes. Both have all objects in an ordered listing,
	// and the one without uploads also in an unordered one.
	lab := harness.Start(t)
	lab.OwnBuckets(quiet, busy)
	for i := range pendingUploads {
		request(t, lab, http.MethodPost, fmt.Sprintf("/%s/upload-%04d?uploads=", busy, i), "")
	}
	for _, bucket := range []string{quiet, busy} {
		for _, key := range keys() {
			request(t, lab, http.MethodPut, "/"+bucket+"/"+key, "data")
		}
	}
	for bucket, unordered := range map[string]bool{quiet: true, busy: false} {
		if missing, extra := compare(list(t, lab, bucket, unordered)); len(missing)+len(extra) > 0 {
			t.Fatalf("control not established: the listing of %s, unordered %t, misses %v and has %v in excess", bucket, unordered, missing, extra)
		}
	}

	// When the bucket with the uploads is listed without an order.
	listed := list(t, lab, busy, true)

	// Then an affected gateway leaves out the object after the first part of 1100
	// entries that it reads from the index, and a fixed one returns all.
	lab.Report(judge(listed))
}

// list follows the pages of a listing to the end and returns all keys.
func list(t *testing.T, lab *harness.Lab, bucket string, unordered bool) []string {
	t.Helper()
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
		if err := xml.Unmarshal(request(t, lab, http.MethodGet, "/"+bucket+"?"+query.Encode(), "").Body, &page); err != nil {
			t.Fatal(err)
		}
		if page.Truncated == nil {
			t.Fatalf("page %d of %s does not say whether it is the last one", pages, bucket)
		}
		found = append(found, page.Keys...)
		if !*page.Truncated {
			t.Logf("%s, unordered %t: %d keys in %d pages", bucket, unordered, len(found), pages)
			return found
		}
		if page.Next == "" || pages > 100 {
			t.Fatalf("page %d of %s has the continuation token %q", pages, bucket, page.Next)
		}
		query.Set("continuation-token", page.Next)
	}
}

func request(t *testing.T, lab *harness.Lab, method, path, body string) harness.S3Response {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", method, path, []byte(body), nil)
	harness.S3Require(t, r, http.StatusOK)
	return r
}

// keys returns the names of the objects in each bucket.
func keys() []string {
	var names []string
	for i := range objects {
		names = append(names, fmt.Sprintf("object-%04d", i))
	}
	return names
}

// compare returns the keys that listed misses and those that it has too many
// times or that do not exist.
func compare(listed []string) (missing, extra []string) {
	extra = slices.Clone(listed)
	for _, key := range keys() {
		if i := slices.Index(extra, key); i >= 0 {
			extra = slices.Delete(extra, i, i+1)
		} else {
			missing = append(missing, key)
		}
	}
	return missing, extra
}
