package ratelimit_set_drops_bucket_attrs_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket, object = "/tc-limited", "/tc-limited/object"

// settings are the documents that the bucket gets, by their subresource.
var settings = map[string]string{
	"policy":    `{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Principal":"*","Action":"s3:DeleteObject","Resource":"arn:aws:s3:::tc-limited/*"}]}`,
	"tagging":   `<Tagging><TagSet><Tag><Key>team</Key><Value>storage</Value></Tag></TagSet></Tagging>`,
	"lifecycle": `<LifecycleConfiguration><Rule><ID>old</ID><Prefix>old/</Prefix><Status>Enabled</Status><Expiration><Days>30</Days></Expiration></Rule></LifecycleConfiguration>`,
}

// TestRateLimitKeepsSettings reports whether a rate limit that an administrator
// sets for a bucket removes its other settings.
func TestRateLimitKeepsSettings(t *testing.T) {
	// Given a bucket with tags, a lifecycle rule and a policy that denies
	// deletions, which its owner cannot do.
	lab := harness.Start(t)
	// The bucket goes with the cluster: its policy stands in the way of a purge.
	require(t, send(t, lab, lab.S3, http.MethodPut, bucket, "", nil), http.StatusOK)
	require(t, send(t, lab, lab.S3, http.MethodPut, object, "data", nil), http.StatusOK)
	for name, document := range settings {
		require(t, send(t, lab, lab.S3, http.MethodPut, bucket+"?"+name, document, nil), http.StatusOK, http.StatusNoContent)
	}
	if s := read(t, lab); s != untouched {
		t.Fatalf("control not established: the bucket before the rate limit: %+v", s)
	}

	// When radosgw-admin sets a rate limit for the bucket.
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "ratelimit", "set", "--ratelimit-scope", "bucket", "--bucket", bucket[1:], "--max-read-ops", "1024")
	var stored struct {
		Limit struct {
			ReadOps int `json:"max_read_ops"`
		} `json:"bucket_ratelimit"`
	}
	document := harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "ratelimit", "get", "--ratelimit-scope", "bucket", "--bucket", bucket[1:])
	if err := json.Unmarshal(document, &stored); err != nil || stored.Limit.ReadOps != 1024 {
		t.Fatalf("condition not established: the rate limit of the bucket (%v): %s", err, document)
	}

	// Then an affected version has removed all other settings, and the owner can
	// delete the object. A fixed one keeps them.
	lab.Report(judge(read(t, lab)))
}

// read reads each setting and tries the deletion that the policy denies.
func read(t *testing.T, lab *harness.Lab) state {
	t.Helper()
	return state{
		Policy:    send(t, lab, lab.S3, http.MethodGet, bucket+"?policy", "", nil),
		Tagging:   send(t, lab, lab.S3, http.MethodGet, bucket+"?tagging", "", nil),
		Lifecycle: send(t, lab, lab.S3, http.MethodGet, bucket+"?lifecycle", "", nil),
		Delete:    send(t, lab, lab.S3, http.MethodDelete, object, "", nil),
	}
}

func send(t *testing.T, lab *harness.Lab, client harness.S3Client, method, path, body string, headers http.Header) reply {
	t.Helper()
	response := harness.S3Do(t, lab.Ctx, client, "s3", method, path, []byte(body), headers)
	r := reply{Status: response.Code}
	if r.Status >= http.StatusBadRequest {
		r.Code = harness.S3ErrorCode(response.Body)
	}
	t.Logf("%s %s: %+v", method, path, r)
	return r
}

func require(t *testing.T, r reply, want ...int) {
	t.Helper()
	if !slices.Contains(want, r.Status) {
		t.Fatalf("got %+v, want %v", r, want)
	}
}
