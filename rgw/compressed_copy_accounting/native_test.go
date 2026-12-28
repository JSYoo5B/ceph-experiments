package compressed_copy_accounting_test

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	ccColdClass = "COLD"
	ccColdPool  = "tc-copy.cold.data"
	ccObject    = "obj"

	// One object per bucket, so no other object can mask a counter.
	compressedSource = "tc-cc-source"
	plainSource      = "tc-cc-plain-source"
	uncompressedCopy = "tc-cc-copy-uncompressed"
	compressedCopy   = "tc-cc-copy-compressed"
	plainCopy        = "tc-cc-copy-plain-control"
)

// TestRGWCompressedCopyAccounting reports whether a copy that decompresses its
// source is accounted with the compressed length instead of the logical one.
func TestRGWCompressedCopyAccounting(t *testing.T) {
	// Given a STANDARD class that compresses with zlib, a COLD class that does
	// not, and the same compressible payload stored in each.
	lab := harness.Start(t)
	lab.AddColdPlacement(ccColdPool, "zlib")
	lab.OwnBuckets(compressedSource, plainSource, uncompressedCopy, compressedCopy, plainCopy)
	data := compressiblePayload()
	putObject(t, lab, compressedSource, "", data)
	putObject(t, lab, plainSource, ccColdClass, data)
	source, plain := observe(t, lab, compressedSource), observe(t, lab, plainSource)

	// When the compressed object is copied to COLD and, as the controls, each
	// object is copied within its class.
	copyObject(t, lab, compressedSource, uncompressedCopy, ccColdClass)
	copyObject(t, lab, compressedSource, compressedCopy, "")
	copyObject(t, lab, plainSource, plainCopy, ccColdClass)

	// Then an affected version counts the compressed bytes for the copy in
	// COLD, and a fixed one the bytes of the payload.
	lab.Report(judgeCopy(data, source, plain,
		observe(t, lab, compressedCopy), observe(t, lab, plainCopy), observe(t, lab, uncompressedCopy)))
}

// compressiblePayload returns about 1 MiB of similar lines.
func compressiblePayload() []byte {
	var payload bytes.Buffer
	for i := 0; payload.Len() < 1<<20; i++ {
		fmt.Fprintf(&payload, "compressible line %08d of the copy accounting case\n", i)
	}
	return payload.Bytes()
}

// storageClass returns headers that name class, or none for the default.
func storageClass(class string) http.Header {
	h := http.Header{}
	if class != "" {
		h.Set("X-Amz-Storage-Class", class)
	}
	return h
}

func putObject(t *testing.T, lab *harness.Lab, bucket, class string, data []byte) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+ccObject, data, storageClass(class)), http.StatusOK)
}

// observe reads the object of bucket: its compression attribute, its bucket
// index entry, the bucket statistics once they count it, its S3 listing
// size and its bytes through a fresh GET.
func observe(t *testing.T, lab *harness.Lab, bucket string) ccObservation {
	t.Helper()
	o := ccObservation{Bucket: bucket}
	var stat struct {
		Compression *ccCompression `json:"compression"`
	}
	if err := json.Unmarshal(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "object", "stat", "--bucket", bucket, "--object", ccObject), &stat); err != nil {
		t.Fatalf("object stat %s/%s: %v", bucket, ccObject, err)
	}
	o.Compression = stat.Compression

	var entries []struct {
		Type  string `json:"type"`
		Entry struct {
			Name string       `json:"name"`
			Meta ccIndexEntry `json:"meta"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "bi", "list", "--bucket", bucket), &entries); err != nil {
		t.Fatalf("bi list %s: %v", bucket, err)
	}
	if len(entries) != 1 || entries[0].Type != "plain" || entries[0].Entry.Name != ccObject {
		t.Fatalf("bi list %s: %+v, want the one plain entry %q", bucket, entries, ccObject)
	}
	o.Index = entries[0].Entry.Meta

	// The statistics are updated with the index entry; wait a bounded time
	// for them to count the object rather than read one stale sample.
	deadline := time.Now().Add(30 * time.Second)
	for {
		var stats struct {
			Usage map[string]ccStats `json:"usage"`
		}
		if err := json.Unmarshal(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "bucket", "stats", "--bucket", bucket), &stats); err != nil {
			t.Fatalf("bucket stats %s: %v", bucket, err)
		}
		o.Stats = stats.Usage["rgw.main"]
		if o.Stats.NumObjects == 1 || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Second)
	}
	if o.Stats.NumObjects != 1 {
		t.Fatalf("bucket stats %s: %+v, want one object", bucket, o.Stats)
	}

	listed := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket, nil, nil)
	harness.S3Require(t, listed, http.StatusOK)
	var listing struct {
		Contents []struct {
			Key  string `xml:"Key"`
			Size int64  `xml:"Size"`
		} `xml:"Contents"`
	}
	if err := xml.Unmarshal(listed.Body, &listing); err != nil || len(listing.Contents) != 1 || listing.Contents[0].Key != ccObject {
		t.Fatalf("listing of %s: %+v (%v)", bucket, listing.Contents, err)
	}
	o.ListedSize = listing.Contents[0].Size

	got := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+ccObject, nil, nil)
	harness.S3Require(t, got, http.StatusOK)
	o.Data = got.Body
	t.Logf("RGW_CC observe %s", o)
	return o
}

// copyObject copies the object of the bucket source to bucket, into the storage
// class if one is named, and requires a CopyObjectResult. A 200 whose body is
// an S3 Error document, in any namespace, fails with that error's code and
// message.
func copyObject(t *testing.T, lab *harness.Lab, source, bucket, class string) {
	t.Helper()
	h := storageClass(class)
	h.Set("X-Amz-Copy-Source", source+"/"+ccObject)
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+ccObject, nil, h)
	t.Logf("RGW_CC copy source=%s/%s dest=%s/%s storage-class=%q status=%d code=%s", source, ccObject, bucket, ccObject, class, r.Code, harness.S3ErrorCode(r.Body))
	harness.S3Require(t, r, http.StatusOK)
	classified, err := harness.S3ClassifyResultBody(r.Body, "CopyObjectResult")
	if err != nil {
		t.Fatalf("copy to %s answered 200 with an unclassified body: %v", bucket, err)
	}
	if classified.Error {
		t.Fatalf("copy to %s answered 200 with an embedded S3 error %s %q", bucket, classified.Code, classified.Message)
	}
	var result struct {
		ETag string `xml:"ETag"`
	}
	if err := xml.Unmarshal(r.Body, &result); err != nil || result.ETag == "" {
		t.Fatalf("copy to %s answered a CopyObjectResult without an ETag (%v)", bucket, err)
	}
}
