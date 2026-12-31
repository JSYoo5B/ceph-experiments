package single_part_multipart_read

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-single-part"

// object is an object that was uploaded in parts.
type object struct {
	name  string
	parts [][]byte
}

func (o object) path() string { return "/" + bucket + "/" + o.name }

// uploadParts uploads an object in parts of these sizes, each with other bytes. It requires
// that the result is a multipart object with as many parts: the ETag ends with their number,
// and the manifest begins with part 1.
func uploadParts(lab *harness.Lab, name string, sizes ...int) object {
	lab.T.Helper()
	o := object{name: name}
	for i, size := range sizes {
		text := fmt.Sprintf("part %d of %s\n", i+1, name)
		o.parts = append(o.parts, bytes.Repeat([]byte(text), size/len(text)+1)[:size])
	}
	harness.S3Multipart(lab.T, lab.Ctx, lab.S3, o.path(), nil, o.parts...)
	head := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodHead, o.path(), nil, nil)
	harness.S3Require(lab.T, head, http.StatusOK)
	etag := strings.Trim(head.Headers.Get("ETag"), `"`)
	first := firstPartInManifest(lab, name)
	if !strings.HasSuffix(etag, fmt.Sprintf("-%d", len(sizes))) || first != 1 {
		lab.T.Fatalf("condition not established: %s is not a multipart object of %d parts: ETag %q, first part %d", name, len(sizes), etag, first)
	}
	requireWhole(lab, o)
	return o
}

// firstPartInManifest returns the number of the first part in the manifest of the object, or
// 0 without one.
func firstPartInManifest(lab *harness.Lab, name string) int {
	lab.T.Helper()
	rules := harness.Decode[struct {
		Manifest struct {
			Rules []struct {
				Val struct {
					StartPart int `json:"start_part_num"`
				} `json:"val"`
			} `json:"rules"`
		} `json:"manifest"`
	}](lab.T, string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "object", "stat", "--bucket", bucket, "--object", name))).Manifest.Rules
	if len(rules) == 0 {
		return 0
	}
	return rules[0].Val.StartPart
}

// requireWhole requires that a GET without a part number returns the whole object.
func requireWhole(lab *harness.Lab, o object) {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, o.path(), nil, nil)
	if r.Code != http.StatusOK || !bytes.Equal(r.Body, bytes.Join(o.parts, nil)) {
		lab.T.Fatalf("condition not established: a GET of %s answers %d with %d bytes, which are not the object", o.name, r.Code, len(r.Body))
	}
}
