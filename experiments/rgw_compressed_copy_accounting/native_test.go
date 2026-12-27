package rgw_compressed_copy_accounting_test

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

const (
	ccColdClass = "COLD"
	ccColdPool  = "tc-copy.cold.data"
	ccObject    = "obj"
)

type ccCase struct {
	ctx     context.Context
	gateway *rgw.Gateway
	client  harness.S3HTTPClient
}

func (c *ccCase) signed(t *testing.T, ctx context.Context, method, path string, payload []byte, headers http.Header) harness.RGWBackendResponse {
	t.Helper()
	return harness.RGWBackendSigned(t, ctx, c.client, "s3", method, path, payload, headers)
}

func (c *ccCase) admin(t *testing.T, args ...string) []byte {
	t.Helper()
	return harness.RGWBackendAdmin(t, c.ctx, c.gateway, args...)
}

type ccBlock struct {
	Len uint64 `json:"len"`
}

// ccCompression is the decoded user.rgw.compression attribute of an
// object, as radosgw-admin object stat prints it.
type ccCompression struct {
	Type     string    `json:"compression_type"`
	OrigSize uint64    `json:"orig_size"`
	Blocks   []ccBlock `json:"blocks"`
}

// stored is the sum of the compressed block lengths, the raw bytes the
// object occupies.
func (c ccCompression) stored() uint64 {
	var n uint64
	for _, b := range c.Blocks {
		n += b.Len
	}
	return n
}

// ccIndexEntry is the bucket index entry of the case's one object: Size is
// the raw (possibly compressed) byte count, AccountedSize the logical one.
type ccIndexEntry struct {
	Size          uint64 `json:"size"`
	AccountedSize uint64 `json:"accounted_size"`
	StorageClass  string `json:"storage_class"`
}

// ccStats is the rgw.main usage of a bucket: Size is the accounted
// (logical) total, SizeUtilized the raw one, SizeActual the rounded one.
type ccStats struct {
	Size         uint64 `json:"size"`
	SizeActual   uint64 `json:"size_actual"`
	SizeUtilized uint64 `json:"size_utilized"`
	NumObjects   uint64 `json:"num_objects"`
}

// ccObservation is everything the case reads about the object of one
// bucket, through radosgw-admin and S3.
type ccObservation struct {
	Bucket      string
	Compression *ccCompression
	Index       ccIndexEntry
	Stats       ccStats
	ListedSize  int64
	Data        []byte
}

func (o ccObservation) String() string {
	compression := "none"
	if o.Compression != nil {
		compression = fmt.Sprintf("%s orig_size=%d stored=%d", o.Compression.Type, o.Compression.OrigSize, o.Compression.stored())
	}
	return fmt.Sprintf("bucket=%s compression=(%s) index=(size=%d accounted_size=%d storage_class=%q) stats=(size=%d size_actual=%d size_utilized=%d num_objects=%d) listed_size=%d get_bytes=%d",
		o.Bucket, compression, o.Index.Size, o.Index.AccountedSize, o.Index.StorageClass,
		o.Stats.Size, o.Stats.SizeActual, o.Stats.SizeUtilized, o.Stats.NumObjects, o.ListedSize, len(o.Data))
}

// observe reads the object of bucket: its compression attribute, its bucket
// index entry, the bucket statistics once they count it, its S3 listing
// size and its bytes through a fresh GET.
func (c *ccCase) observe(t *testing.T, bucket string) ccObservation {
	t.Helper()
	o := ccObservation{Bucket: bucket}
	var stat struct {
		Compression *ccCompression `json:"compression"`
	}
	if err := json.Unmarshal(c.admin(t, "object", "stat", "--bucket", bucket, "--object", ccObject), &stat); err != nil {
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
	if err := json.Unmarshal(c.admin(t, "bi", "list", "--bucket", bucket), &entries); err != nil {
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
		if err := json.Unmarshal(c.admin(t, "bucket", "stats", "--bucket", bucket), &stats); err != nil {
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

	listed := c.signed(t, c.ctx, http.MethodGet, "/"+bucket, nil, nil)
	harness.RGWBackendRequire(t, listed, http.StatusOK)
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

	got := c.signed(t, c.ctx, http.MethodGet, "/"+bucket+"/"+ccObject, nil, nil)
	harness.RGWBackendRequire(t, got, http.StatusOK)
	o.Data = got.Body
	t.Logf("RGW_CC observe %s", o)
	return o
}

// copyObject copies source to bucket/obj with headers and requires a
// CopyObjectResult. A 200 whose body is an S3 Error document, in any
// namespace, fails with that error's code and message.
func (c *ccCase) copyObject(t *testing.T, source, bucket string, headers http.Header) {
	t.Helper()
	h := headers.Clone()
	if h == nil {
		h = http.Header{}
	}
	h.Set("X-Amz-Copy-Source", source)
	r := c.signed(t, c.ctx, http.MethodPut, "/"+bucket+"/"+ccObject, nil, h)
	t.Logf("RGW_CC copy source=%s dest=%s/%s storage-class=%q status=%d code=%s", source, bucket, ccObject, h.Get("X-Amz-Storage-Class"), r.Code, harness.RGWBackendErrorCode(r.Body))
	harness.RGWBackendRequire(t, r, http.StatusOK)
	classified, err := harness.RGWClassifyResultBody(r.Body, "CopyObjectResult")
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

// cleanup deletes the object and then each bucket of buckets, the ones the
// test created.
func (c *ccCase) cleanup(t *testing.T, buckets []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	failed := false
	for _, bucket := range buckets {
		if r := c.signed(t, ctx, http.MethodDelete, "/"+bucket+"/"+ccObject, nil, nil); r.Code != http.StatusNoContent {
			t.Errorf("RGW_CC cleanup failed: delete %s/%s: %d", bucket, ccObject, r.Code)
			failed = true
		}
		if r := c.signed(t, ctx, http.MethodDelete, "/"+bucket, nil, nil); r.Code != http.StatusNoContent {
			t.Errorf("RGW_CC cleanup failed: delete bucket %s: %d %s", bucket, r.Code, harness.RGWBackendErrorCode(r.Body))
			failed = true
		}
	}
	// The placement edits stay with the zone; the cluster that holds them is
	// removed by its own cleanup.
	t.Logf("RGW_CC cleanup buckets=%d failed=%t", len(buckets), failed)
}

func TestRGWCompressedCopyAccounting(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	t.Logf("RGW_CC image=%s", image)
	cluster, _ := harness.NewSingleImageCluster(t, ceph.Run, image, ceph.WithClusterConfig(ceph.ClusterConfig{}.WithOSDCount(1)))
	gateway, err := rgw.Start(ctx, cluster, rgw.Config{})
	if err != nil {
		t.Fatal(err)
	}
	versions, err := cluster.Ceph(ctx, "versions")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("RGW_CC daemons=%s", strings.Join(strings.Fields(string(versions)), " "))
	t.Logf("RGW_CC gateway=%s", strings.TrimSpace(harness.ExecOutput(t, ctx, gateway, "radosgw", "--version")))
	c := &ccCase{ctx: ctx, gateway: gateway, client: harness.S3HTTPClient{AccessKey: gateway.AccessKey, SecretKey: gateway.SecretKey, Region: gateway.Region, HTTP: &http.Client{Timeout: 30 * time.Second}}}
	c.client.Endpoint = harness.RGWColdPlacement(t, ctx, cluster, gateway, ccColdPool, "zlib")

	// One object per bucket, so no other object can mask a counter.
	const (
		source        = "tc-cc-source"
		plainSource   = "tc-cc-plain-source"
		uncompressed  = "tc-cc-copy-uncompressed"
		compressed    = "tc-cc-copy-compressed"
		plainControl  = "tc-cc-copy-plain-control"
		storageHeader = "X-Amz-Storage-Class"
	)
	if err := harness.RGWOwnBuckets(t, harness.RGWBackendBucketCreator(t, ctx, c.client), func(created []string) { c.cleanup(t, created) },
		source, plainSource, uncompressed, compressed, plainControl); err != nil {
		t.Fatal(err)
	}

	var payload bytes.Buffer
	for i := 0; payload.Len() < 1<<20; i++ {
		fmt.Fprintf(&payload, "compressible line %08d of the copy accounting case\n", i)
	}
	data := payload.Bytes()

	harness.RGWBackendRequire(t, c.signed(t, ctx, http.MethodPut, "/"+source+"/"+ccObject, data, nil), http.StatusOK)
	harness.RGWBackendRequire(t, c.signed(t, ctx, http.MethodPut, "/"+plainSource+"/"+ccObject, data, http.Header{storageHeader: {ccColdClass}}), http.StatusOK)

	src, plain := c.observe(t, source), c.observe(t, plainSource)
	c.copyObject(t, source+"/"+ccObject, uncompressed, http.Header{storageHeader: {ccColdClass}})
	c.copyObject(t, source+"/"+ccObject, compressed, nil)
	c.copyObject(t, plainSource+"/"+ccObject, plainControl, http.Header{storageHeader: {ccColdClass}})
	symptoms, err := judgeCopy(data, src, plain, c.observe(t, compressed), c.observe(t, plainControl), c.observe(t, uncompressed))
	if err != nil {
		t.Fatal(err)
	}
	experiment.Report(t, "rgw_compressed_copy_accounting", image, symptoms)
}

// judgeCopy accepts only a consistent logical size or the compressed
// source length. A partial mismatch could be a different accounting bug.
func judgeCopy(data []byte, src, plain, compressed, plainCopy, dst ccObservation) ([]string, error) {
	logical := uint64(len(data))
	for _, check := range []struct {
		object        ccObservation
		zlib, trigger bool
	}{
		{object: src, zlib: true}, {object: plain}, {object: compressed, zlib: true},
		{object: plainCopy}, {object: dst, trigger: true},
	} {
		o := check.object
		if logical == 0 || !bytes.Equal(o.Data, data) || o.Stats.NumObjects != 1 || o.Stats.SizeUtilized != o.Index.Size {
			return nil, fmt.Errorf("invalid data or raw size: %s", o)
		}
		if check.zlib {
			if o.Compression == nil || o.Compression.Type != "zlib" ||
				o.Compression.OrigSize != logical || o.Compression.stored() != o.Index.Size ||
				o.Index.Size == 0 || o.Index.Size >= logical ||
				(o.Index.StorageClass != "" && o.Index.StorageClass != "STANDARD") {
				return nil, fmt.Errorf("expected compressed STANDARD object: %s", o)
			}
		} else if o.Compression != nil || o.Index.StorageClass != ccColdClass || o.Index.Size != logical {
			return nil, fmt.Errorf("expected uncompressed COLD object: %s", o)
		}
		if o.Index.AccountedSize != o.Stats.Size || int64(o.Index.AccountedSize) != o.ListedSize {
			return nil, fmt.Errorf("inconsistent accounting: %s", o)
		}
		if !check.trigger && o.Index.AccountedSize != logical {
			return nil, fmt.Errorf("control lost logical size: %s", o)
		}
	}
	switch dst.Index.AccountedSize {
	case logical:
		return nil, nil
	case src.Index.Size:
		return []string{fmt.Sprintf("index, listing and stats count %d compressed bytes for %d logical bytes", src.Index.Size, logical)}, nil
	default:
		return nil, fmt.Errorf("unexpected copy size: %s", dst)
	}
}
