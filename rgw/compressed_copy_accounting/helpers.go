package compressed_copy_accounting

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// object is the name of the one object in each bucket. No other object can hide a wrong
// counter.
const object = "obj"

func bucketNames(c copyCase) (source, destination string) {
	prefix := "tc-cc-" + strings.ToLower(c.from) + "-to-" + strings.ToLower(c.to)
	return prefix + "-source", prefix + "-copy"
}

// compressibleData returns similar lines with at least size bytes.
func compressibleData(size int) []byte {
	var data bytes.Buffer
	for i := 0; data.Len() < size; i++ {
		fmt.Fprintf(&data, "compressible line %08d of the copy accounting case\n", i)
	}
	return data.Bytes()
}

// inClass returns the headers for the storage class. STANDARD is the default and needs none.
func inClass(class string) http.Header {
	h := http.Header{}
	if class != "STANDARD" {
		h.Set("X-Amz-Storage-Class", class)
	}
	return h
}

func upload(lab *harness.Lab, bucket, class string, data []byte) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+object, data, inClass(class)), http.StatusOK)
}

// copyObject copies the object of the bucket source to the bucket destination.
func copyObject(lab *harness.Lab, source, destination, class string) {
	lab.T.Helper()
	h := inClass(class)
	h.Set("X-Amz-Copy-Source", source+"/"+object)
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+destination+"/"+object, nil, h)
	harness.S3Require(lab.T, r, http.StatusOK)
	if err := copyError(r.Body); err != nil {
		lab.T.Fatalf("copy to %s: %v", destination, err)
	}
}

// copyError returns an error unless body is the result of a copy. RGW can send the status 200
// before the copy ends and then report an error in the body.
func copyError(body []byte) error {
	var result struct {
		XMLName             xml.Name
		ETag, Code, Message string
	}
	if err := xml.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("the body after the status 200: %w", err)
	}
	if result.XMLName.Local != "CopyObjectResult" || result.ETag == "" {
		return fmt.Errorf("the body after the status 200 is a %s with the ETag %q: %s %q", result.XMLName.Local, result.ETag, result.Code, result.Message)
	}
	return nil
}

// compression is the attribute of a compressed object. Its blocks are the compressed ones.
type compression struct {
	Type     string `json:"compression_type"`
	OrigSize uint64 `json:"orig_size"`
	Blocks   []struct {
		Len uint64 `json:"len"`
	} `json:"blocks"`
}

func (c compression) stored() uint64 {
	var n uint64
	for _, b := range c.Blocks {
		n += b.Len
	}
	return n
}

// sizes are the three places where the logical size of an object is counted.
type sizes struct{ Index, Listing, Statistics uint64 }

func sameSizes(n uint64) sizes { return sizes{Index: n, Listing: n, Statistics: n} }

// observation is what radosgw-admin and S3 tell about the object of a bucket.
type observation struct {
	Bucket string
	// Compression is nil if the object is not compressed.
	Compression *compression
	Class       string
	// Raw is the number of stored bytes in the bucket index, and RawStatistics the one in
	// the statistics of the bucket.
	Raw, RawStatistics uint64
	Counted            sizes
	Data               []byte
}

func (o observation) String() string {
	attribute := "none"
	if o.Compression != nil {
		attribute = fmt.Sprintf("%s of %d to %d bytes", o.Compression.Type, o.Compression.OrigSize, o.Compression.stored())
	}
	return fmt.Sprintf("bucket %s, compression %s, class %q, raw size %d (statistics: %d), counted %+v, read %d bytes",
		o.Bucket, attribute, o.Class, o.Raw, o.RawStatistics, o.Counted, len(o.Data))
}

func observe(lab *harness.Lab, bucket string) observation {
	lab.T.Helper()
	o := observation{Bucket: bucket}
	o.Compression = harness.Decode[struct {
		Compression *compression `json:"compression"`
	}](lab.T, admin(lab, "object", "stat", "--bucket", bucket, "--object", object)).Compression
	o.readIndex(lab)
	o.readStatistics(lab)
	o.readListing(lab)
	got := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+object, nil, nil)
	harness.S3Require(lab.T, got, http.StatusOK)
	o.Data = got.Body
	lab.T.Logf("%s", o)
	return o
}

func (o *observation) readIndex(lab *harness.Lab) {
	lab.T.Helper()
	entries := harness.Decode[[]struct {
		Type  string `json:"type"`
		Entry struct {
			Name string `json:"name"`
			Meta struct {
				Size          uint64 `json:"size"`
				AccountedSize uint64 `json:"accounted_size"`
				StorageClass  string `json:"storage_class"`
			} `json:"meta"`
		} `json:"entry"`
	}](lab.T, admin(lab, "bi", "list", "--bucket", o.Bucket))
	if len(entries) != 1 || entries[0].Type != "plain" || entries[0].Entry.Name != object {
		lab.T.Fatalf("the index of %s has %+v, want one plain entry for %q", o.Bucket, entries, object)
	}
	meta := entries[0].Entry.Meta
	o.Raw, o.Counted.Index, o.Class = meta.Size, meta.AccountedSize, meta.StorageClass
}

// readStatistics waits up to 30 seconds until the statistics of the bucket count the object.
func (o *observation) readStatistics(lab *harness.Lab) {
	lab.T.Helper()
	type usage struct {
		Size         uint64 `json:"size"`
		SizeUtilized uint64 `json:"size_utilized"`
		NumObjects   uint64 `json:"num_objects"`
	}
	var got usage
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(time.Second) {
		got = harness.Decode[struct {
			Usage map[string]usage `json:"usage"`
		}](lab.T, admin(lab, "bucket", "stats", "--bucket", o.Bucket)).Usage["rgw.main"]
		if got.NumObjects == 1 {
			break
		}
		if time.Now().After(deadline) {
			lab.T.Fatalf("the statistics of %s: %+v, want one object", o.Bucket, got)
		}
	}
	o.RawStatistics, o.Counted.Statistics = got.SizeUtilized, got.Size
}

func (o *observation) readListing(lab *harness.Lab) {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+o.Bucket, nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	var listing struct {
		Contents []struct {
			Key  string
			Size uint64
		}
	}
	if err := xml.Unmarshal(r.Body, &listing); err != nil || len(listing.Contents) != 1 || listing.Contents[0].Key != object {
		lab.T.Fatalf("the listing of %s: %+v (%v)", o.Bucket, listing.Contents, err)
	}
	o.Counted.Listing = listing.Contents[0].Size
}

func admin(lab *harness.Lab, args ...string) string {
	lab.T.Helper()
	return string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, args...))
}

func requireStored(t *testing.T, o observation, class string, data []byte) {
	t.Helper()
	if err := checkStored(o, class, data); err != nil {
		t.Fatalf("condition not established: %v: %s", err, o)
	}
}

func requireCountedSize(t *testing.T, o observation, size int) {
	t.Helper()
	if o.Counted != sameSizes(uint64(size)) {
		t.Fatalf("control not established: the object counts with another size than %d: %s", size, o)
	}
}

// checkStored returns an error unless the object reads back as data and is stored as its class
// says: smaller with zlib in STANDARD, and with every byte in COLD.
func checkStored(o observation, class string, data []byte) error {
	logical := uint64(len(data))
	switch {
	case !bytes.Equal(o.Data, data):
		return fmt.Errorf("the object has other data")
	case o.RawStatistics != o.Raw:
		return fmt.Errorf("the index and the statistics have different raw sizes")
	case class == "STANDARD":
		if o.Class != "" && o.Class != "STANDARD" {
			return fmt.Errorf("the object is not in STANDARD")
		}
		if o.Compression == nil || o.Compression.Type != "zlib" || o.Compression.OrigSize != logical ||
			o.Compression.stored() != o.Raw || o.Raw == 0 || o.Raw >= logical {
			return fmt.Errorf("the object is not compressed with zlib")
		}
	case o.Class != class:
		return fmt.Errorf("the object is not in %s", class)
	case o.Compression != nil || o.Raw != logical:
		return fmt.Errorf("the object is compressed")
	}
	return nil
}
