package multipart_object_tags_unreadable_test

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "tc-tags"
	// policy lets the user "tc-reader" read all objects but those with the tag.
	policy = `{"Version":"2012-10-17","Statement":[
{"Effect":"Allow","Principal":{"AWS":"arn:aws:iam:::user/tc-reader"},"Action":"s3:GetObject","Resource":"arn:aws:s3:::tc-tags/*"},
{"Effect":"Deny","Principal":{"AWS":"arn:aws:iam:::user/tc-reader"},"Action":"s3:GetObject","Resource":"arn:aws:s3:::tc-tags/*","Condition":{"StringEquals":{"s3:ExistingObjectTag/classification":"secret"}}}]}`
)

// TestMultipartTags reports whether the tags of a multipart upload are lost.
func TestMultipartTags(t *testing.T) {
	// Given a bucket whose policy denies a user to read objects with a tag.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	reader := createUser(t, lab, "tc-reader")
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?policy", []byte(policy), nil), http.StatusOK, http.StatusNoContent)

	// When the owner uploads objects with this tag, one in a single request and one
	// as a multipart upload, and an object without tags.
	tag := http.Header{"X-Amz-Tagging": {"classification=secret"}}
	for path, header := range map[string]http.Header{"/single": tag, "/plain": nil} {
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+path, []byte("data"), header), http.StatusOK)
	}
	harness.S3Multipart(t, lab.Ctx, lab.S3, "/"+bucket+"/multipart", tag, []byte("data"))

	// Then an affected version returns no tags for the multipart upload and lets the
	// user read it. A fixed one treats both tagged objects alike.
	read := func(key string) object {
		return object{
			Tags: readTags(t, lab, "/"+bucket+"/"+key),
			Get:  do(t, lab, reader, http.MethodGet, "/"+bucket+"/"+key, nil, nil),
		}
	}
	o := observation{Plain: read("plain"), Single: read("single"), Multipart: read("multipart")}
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

// readTags returns the tags of the object as "key=value;". An affected gateway
// begins the answer and ends it when it cannot decode the tags, so the document can
// be incomplete.
func readTags(t *testing.T, lab *harness.Lab, path string) string {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, path+"?tagging", nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	var result struct {
		Tags []struct {
			Key, Value string
		} `xml:"TagSet>Tag"`
	}
	if err := xml.Unmarshal(r.Body, &result); err != nil {
		t.Logf("the tags of %s are no complete document: %q", path, r.Body)
		return ""
	}
	tags := ""
	for _, tag := range result.Tags {
		tags += tag.Key + "=" + tag.Value + ";"
	}
	return tags
}

// do sends a request and returns its answer.
func do(t *testing.T, lab *harness.Lab, client harness.S3Client, method, path string, body []byte, headers http.Header) answer {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, client, "s3", method, path, body, headers)
	a := answer{Status: r.Code}
	if r.Code != http.StatusOK {
		a.Error = harness.S3ErrorCode(r.Body)
	}
	t.Logf("%s %s: %+v", method, path, a)
	return a
}

// createUser creates the user and returns a client with its key.
func createUser(t *testing.T, lab *harness.Lab, uid string) harness.S3Client {
	t.Helper()
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	out := harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "user", "create", "--uid", uid, "--display-name", uid)
	if json.Unmarshal(out, &user) != nil || len(user.Keys) != 1 {
		t.Fatalf("condition not established: got %d bytes without a user that has one key", len(out))
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = user.Keys[0].AccessKey, user.Keys[0].SecretKey
	return client
}
