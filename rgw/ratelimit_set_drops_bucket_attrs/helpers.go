package ratelimit_set_drops_bucket_attrs

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket, object = "tc-limited", "object"

// reply is the status of an answer and the S3 code of an error.
type reply struct {
	Status int
	Code   string
}

func (r reply) missing() bool { return r.Status == http.StatusNotFound && r.Code != "NoSuchBucket" }

// state has the answers to a GET of each setting and to a DELETE of the object.
type state struct{ Policy, Tagging, Lifecycle, Delete reply }

var (
	found     = reply{Status: http.StatusOK}
	untouched = state{Policy: found, Tagging: found, Lifecycle: found, Delete: reply{http.StatusForbidden, "AccessDenied"}}
)

// allGone tells whether the bucket has none of its settings and the deletion succeeded.
func (s state) allGone() bool {
	return s.Policy.missing() && s.Tagging.missing() && s.Lifecycle.missing() && s.Delete.Status == http.StatusNoContent
}

// createBucketWithObject creates the bucket, which goes with the cluster: its policy stands in
// the way of a purge.
func createBucketWithObject(lab *harness.Lab) {
	lab.T.Helper()
	put(lab, "/"+bucket, "", http.StatusOK)
	put(lab, "/"+bucket+"/"+object, "data", http.StatusOK)
}

func setPolicyTagsAndLifecycle(lab *harness.Lab) {
	lab.T.Helper()
	for name, document := range map[string]string{
		"policy":    `{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Principal":"*","Action":"s3:DeleteObject","Resource":"arn:aws:s3:::` + bucket + `/*"}]}`,
		"tagging":   `<Tagging><TagSet><Tag><Key>team</Key><Value>storage</Value></Tag></TagSet></Tagging>`,
		"lifecycle": `<LifecycleConfiguration><Rule><ID>old</ID><Prefix>old/</Prefix><Status>Enabled</Status><Expiration><Days>30</Days></Expiration></Rule></LifecycleConfiguration>`,
	} {
		put(lab, "/"+bucket+"?"+name, document, http.StatusOK, http.StatusNoContent)
	}
}

func put(lab *harness.Lab, path, body string, allowed ...int) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte(body), nil), allowed...)
}

// observe reads each setting and tries the deletion that the policy denies.
func observe(lab *harness.Lab) state {
	lab.T.Helper()
	send := func(method, path string) reply {
		lab.T.Helper()
		response := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", method, path, nil, nil)
		r := reply{Status: response.Code}
		if r.Status >= http.StatusBadRequest {
			r.Code = harness.S3ErrorCode(response.Body)
		}
		return r
	}
	s := state{
		Policy:    send(http.MethodGet, "/"+bucket+"?policy"),
		Tagging:   send(http.MethodGet, "/"+bucket+"?tagging"),
		Lifecycle: send(http.MethodGet, "/"+bucket+"?lifecycle"),
		Delete:    send(http.MethodDelete, "/"+bucket+"/"+object),
	}
	lab.T.Logf("%+v", s)
	return s
}

func requireUntouched(t *testing.T, s state) {
	t.Helper()
	if s != untouched {
		t.Fatalf("control not established: the bucket before the rate limit: %+v", s)
	}
}

// requireReadLimit requires that the bucket has the rate limit.
func requireReadLimit(lab *harness.Lab, ops int) {
	lab.T.Helper()
	document := string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "ratelimit", "get", "--ratelimit-scope", "bucket", "--bucket", bucket))
	stored := harness.Decode[struct {
		Limit struct {
			ReadOps int `json:"max_read_ops"`
		} `json:"bucket_ratelimit"`
	}](lab.T, document)
	if stored.Limit.ReadOps != ops {
		lab.T.Fatalf("condition not established: the rate limit of the bucket: %s", document)
	}
}
