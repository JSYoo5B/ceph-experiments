package multipart_part_storage_class_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	mpPlacement = "default-placement"
	mpColdClass = "COLD"
	mpColdPool  = "tc-mp.cold.data"
	mpObject    = "obj"
	// The first part is the smallest valid non-final part, 5 MiB; the
	// second is short. Each part's bytes are distinguishable.
	mpFirstPart  = 5 << 20
	mpSecondPart = 1 << 16

	coldBucket     = "tc-mp-cold"
	standardBucket = "tc-mp-standard"
)

// TestRGWMultipartPartStorageClass reports whether RGW finds a numbered part of
// an object whose storage class has a pool of its own.
func TestRGWMultipartPartStorageClass(t *testing.T) {
	// Given a COLD class on its own pool and the same two-part object in COLD
	// and in STANDARD. Both read back as a whole.
	lab := harness.Start(t)
	lab.AddColdPlacement(mpColdPool, "")
	lab.OwnBuckets(coldBucket, standardBucket)
	parts := distinctParts()
	upload(t, lab, coldBucket, mpColdClass, parts)
	upload(t, lab, standardBucket, "", parts)
	requirePlacement(t, lab, coldBucket, mpPlacement+"/"+mpColdClass)
	requirePlacement(t, lab, standardBucket, mpPlacement, mpPlacement+"/STANDARD")
	requireWhole(t, lab, standardBucket, "STANDARD", parts)
	requireWhole(t, lab, coldBucket, mpColdClass, parts)

	// When each part is read by its number, and a part that does not exist.
	standard := readParts(t, lab, standardBucket, parts)
	cold := readParts(t, lab, coldBucket, parts)

	// Then an affected version answers InvalidPart for the parts in COLD, and a
	// fixed one their bytes, as for those in STANDARD.
	lab.Report(judgeParts(parts, standard, cold))
}

func distinctParts() [][]byte {
	return [][]byte{bytes.Repeat([]byte("first part of the storage class case\n"), mpFirstPart/37+1)[:mpFirstPart],
		bytes.Repeat([]byte("SECOND PART\n"), mpSecondPart/12+1)[:mpSecondPart]}
}

// upload completes a two-part upload of parts to bucket/obj with the
// storage class header, if any, on the initiation.
func upload(t *testing.T, lab *harness.Lab, bucket, class string, parts [][]byte) {
	t.Helper()
	init := http.Header{}
	if class != "" {
		init.Set("X-Amz-Storage-Class", class)
	}
	harness.S3Multipart(t, lab.Ctx, lab.S3, "/"+bucket+"/"+mpObject, init, parts...)
}

// requirePlacement requires that the manifest places the parts of the object by
// one of the rules.
func requirePlacement(t *testing.T, lab *harness.Lab, bucket string, rules ...string) {
	t.Helper()
	var stat struct {
		Manifest struct {
			HeadRule string `json:"head_placement_rule"`
			Tail     struct {
				Rule string `json:"placement_rule"`
			} `json:"tail_placement"`
			Prefix string `json:"prefix"`
		} `json:"manifest"`
	}
	if err := json.Unmarshal(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "object", "stat", "--bucket", bucket, "--object", mpObject), &stat); err != nil {
		t.Fatalf("object stat %s/%s: %v", bucket, mpObject, err)
	}
	rule := stat.Manifest.Tail.Rule
	t.Logf("RGW_MP placement bucket=%s head_rule=%q tail_rule=%q has_prefix=%t", bucket, stat.Manifest.HeadRule, rule, stat.Manifest.Prefix != "")
	if !slices.Contains(rules, rule) {
		t.Fatalf("condition not established: the parts of %s have the tail rule %q, want one of %q", bucket, rule, rules)
	}
}

// requireWhole requires that the object has the storage class and that an
// ordinary GET returns the bytes of all parts.
func requireWhole(t *testing.T, lab *harness.Lab, bucket, expected string, parts [][]byte) {
	t.Helper()
	whole := bytes.Join(parts, nil)
	head := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodHead, "/"+bucket+"/"+mpObject, nil, nil)
	class := head.Headers.Get("X-Amz-Storage-Class")
	if class == "" {
		class = "STANDARD"
	}
	got := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+mpObject, nil, nil)
	if head.Code != http.StatusOK || class != expected || head.Headers.Get("Content-Length") != strconv.Itoa(len(whole)) || got.Code != http.StatusOK || !bytes.Equal(got.Body, whole) {
		t.Fatalf("whole object %s: HEAD %d class=%q length=%q GET %d bytes=%d", bucket, head.Code, class, head.Headers.Get("Content-Length"), got.Code, len(got.Body))
	}
}

// readParts reads parts 1 and 2 with GET and HEAD, and part 3, which does not
// exist, with GET.
func readParts(t *testing.T, lab *harness.Lab, bucket string, parts [][]byte) [5]mpRead {
	t.Helper()
	var reads [5]mpRead
	for i, part := range parts {
		reads[2*i] = readPart(t, lab, http.MethodGet, bucket, i+1, part)
		reads[2*i+1] = readPart(t, lab, http.MethodHead, bucket, i+1, part)
	}
	reads[4] = readPart(t, lab, http.MethodGet, bucket, 3, nil)
	return reads
}

func readPart(t *testing.T, lab *harness.Lab, method, bucket string, part int, want []byte) mpRead {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", method, fmt.Sprintf("/%s/%s?partNumber=%d", bucket, mpObject, part), nil, nil)
	read := mpRead{Method: method, Part: part, Status: r.Code, PartsCount: r.Headers.Get("X-Amz-Mp-Parts-Count"), Code: harness.S3ErrorCode(r.Body)}
	read.Length, _ = strconv.ParseInt(r.Headers.Get("Content-Length"), 10, 64)
	if method == http.MethodGet && want != nil {
		read.BodyMatches = bytes.Equal(r.Body, want)
	}
	t.Logf("RGW_MP read bucket=%s %s", bucket, read)
	return read
}
