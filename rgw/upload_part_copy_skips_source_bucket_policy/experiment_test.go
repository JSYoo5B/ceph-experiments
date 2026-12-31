package upload_part_copy_skips_source_bucket_policy

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestPartCopySourcePolicy copies an object with UploadPartCopy although the policy of its
// bucket denies the user to read it.
func TestPartCopySourcePolicy(t *testing.T) {
	// Given an object of 6 MiB that its ACL lets another user read, who can copy it as a part.
	// Then the policy of the source bucket denies this user to read its objects, which a GET
	// and CopyObject obey.
	lab := harness.Start(t)
	owner, reader := createUser(lab, "tc-owner"), createUser(lab, "tc-reader")
	data := bytes.Repeat([]byte("0123456789abcdef"), 6<<20/16)
	put(lab, owner, "/tc-source", nil, nil)
	put(lab, reader, "/tc-target", nil, nil)
	put(lab, owner, "/tc-source/object", data, http.Header{"X-Amz-Grant-Read": {"id=tc-reader"}})
	requireCopied(t, copyPart(lab, reader, "/tc-source/object", "/tc-target/allowed", data))
	put(lab, owner, "/tc-source?policy", []byte(`{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Principal":{"AWS":["arn:aws:iam:::user/tc-reader"]},"Action":"s3:GetObject","Resource":"arn:aws:s3:::tc-source/*"}]}`), nil)
	requireForbidden(lab, reader, http.MethodGet, "/tc-source/object", nil)
	requireForbidden(lab, reader, http.MethodPut, "/tc-target/object-copy", http.Header{"X-Amz-Copy-Source": {"/tc-source/object"}})

	// When this user copies the object as a part.
	got := copyPart(lab, reader, "/tc-source/object", "/tc-target/denied", data)

	// Then the copy is denied. The defect is reproduced if the user gets the data.
	switch got {
	case copied:
		lab.Reproduced("the user read a denied object through UploadPartCopy")
	case denied:
		lab.NotReproduced()
	default:
		t.Fatalf("the part was neither copied nor denied: %+v", got)
	}
}
