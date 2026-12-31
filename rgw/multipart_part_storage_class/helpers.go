package multipart_part_storage_class

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const object = "obj"

// upload stores the parts as one object. The storage class STANDARD needs no header.
func upload(lab *harness.Lab, bucket, class string, parts ...[]byte) {
	lab.T.Helper()
	headers := http.Header{}
	if class != "STANDARD" {
		headers.Set("X-Amz-Storage-Class", class)
	}
	harness.S3Multipart(lab.T, lab.Ctx, lab.S3, "/"+bucket+"/"+object, headers, parts...)
}

// requirePlacement requires that the manifest places the parts of the object by one of the
// rules.
func requirePlacement(lab *harness.Lab, bucket string, rules []string) {
	lab.T.Helper()
	var stat struct {
		Manifest struct {
			HeadRule string `json:"head_placement_rule"`
			Tail     struct {
				Rule string `json:"placement_rule"`
			} `json:"tail_placement"`
		} `json:"manifest"`
	}
	if err := json.Unmarshal(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "object", "stat", "--bucket", bucket, "--object", object), &stat); err != nil {
		lab.T.Fatalf("object stat %s/%s: %v", bucket, object, err)
	}
	rule := stat.Manifest.Tail.Rule
	lab.T.Logf("%s: head rule %q, tail rule %q", bucket, stat.Manifest.HeadRule, rule)
	if !slices.Contains(rules, rule) {
		lab.T.Fatalf("condition not established: the parts of %s have the tail rule %q, want one of %q", bucket, rule, rules)
	}
}

// requireWhole requires that the object has the storage class and that an ordinary GET returns
// its bytes.
func requireWhole(lab *harness.Lab, bucket, class string, want []byte) {
	lab.T.Helper()
	head := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodHead, "/"+bucket+"/"+object, nil, nil)
	got := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+object, nil, nil)
	gotClass, length := cmp.Or(head.Headers.Get("X-Amz-Storage-Class"), "STANDARD"), head.Headers.Get("Content-Length")
	if head.Code != http.StatusOK || gotClass != class || length != strconv.Itoa(len(want)) || got.Code != http.StatusOK || !bytes.Equal(got.Body, want) {
		lab.T.Fatalf("condition not established: the whole object in %s: HEAD %d class=%q length=%q, GET %d with %d bytes", bucket, head.Code, gotClass, length, got.Code, len(got.Body))
	}
}

// partRead has the answers to a GET and a HEAD request for a part.
type partRead struct{ Get, Head harness.S3Response }

func readPart(lab *harness.Lab, bucket string, part int) partRead {
	lab.T.Helper()
	path := fmt.Sprintf("/%s/%s?partNumber=%d", bucket, object, part)
	p := partRead{
		Get:  harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, path, nil, nil),
		Head: harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodHead, path, nil, nil),
	}
	lab.T.Logf("%s: %s", path, p)
	return p
}

func (p partRead) String() string {
	show := func(r harness.S3Response) string {
		return fmt.Sprintf("status %d %s, length %q, %q parts", r.Code, harness.S3ErrorCode(r.Body), r.Headers.Get("Content-Length"), r.Headers.Get("X-Amz-Mp-Parts-Count"))
	}
	return "GET " + show(p.Get) + "; HEAD " + show(p.Head)
}

// is tells whether both answers are about the part: they have a status of success, the length
// of the part and the number of parts, and GET has its bytes.
func (p partRead) is(part []byte) bool {
	for _, r := range []harness.S3Response{p.Get, p.Head} {
		if r.Code != http.StatusOK && r.Code != http.StatusPartialContent ||
			r.Headers.Get("Content-Length") != strconv.Itoa(len(part)) || r.Headers.Get("X-Amz-Mp-Parts-Count") != "2" {
			return false
		}
	}
	return bytes.Equal(p.Get.Body, part)
}

// isInvalid tells whether the gateway has answered that the part does not exist. The answer to
// HEAD has no body with the code.
func (p partRead) isInvalid() bool {
	return isInvalidPart(p.Get) && p.Head.Code == http.StatusBadRequest
}

func isInvalidPart(get harness.S3Response) bool {
	return get.Code == http.StatusBadRequest && harness.S3ErrorCode(get.Body) == "InvalidPart"
}

func requirePart(t *testing.T, p partRead, part []byte) {
	t.Helper()
	if !p.is(part) {
		t.Fatalf("control not established: a part in STANDARD: %s", p)
	}
}

func requireInvalid(t *testing.T, p partRead) {
	t.Helper()
	if !isInvalidPart(p.Get) {
		t.Fatalf("control not established: a part that does not exist: %s", p)
	}
}
