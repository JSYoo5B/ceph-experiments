package lifecycle_expiration_header_test

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	noncurrentOnly = "/tc-exp-noncurrent-only"
	both           = "/tc-exp-current-and-noncurrent"
)

// TestRGWLifecycleExpirationHeader reports whether x-amz-expiration announces
// the schedule of noncurrent versions for a request that it does not apply to.
func TestRGWLifecycleExpirationHeader(t *testing.T) {
	// Given two versioned buckets, each with two versions of a key under the
	// prefix of its lifecycle rule and a key outside it. One rule expires only
	// noncurrent versions, the other also the current one.
	lab := harness.Start(t)
	lab.OwnBuckets(noncurrentOnly, both)
	noncurrentKeys := newKeys(t, lab, noncurrentOnly, expRule{ID: "tc-noncurrent-only", Prefix: "docs/", NoncurrentDays: 30})
	bothKeys := newKeys(t, lab, both, expRule{ID: "tc-current-and-noncurrent", Prefix: "docs/", ExpirationDays: 7, NoncurrentDays: 90})

	// When GET and HEAD read the key with and without a version ID, and the key
	// outside the prefix.
	reads := append(noncurrentKeys.read(t, lab), bothKeys.read(t, lab)...)

	// Then an affected version announces the noncurrent days, and a fixed one
	// only the current days, for the request without a version ID.
	lab.Report(judgeExpiration(reads...))
}

// expKeys are the keys of one bucket.
type expKeys struct {
	rule                    expRule
	inside, outside         string
	older, current, foreign expVersion
}

// newKeys writes the keys of bucket and installs rule.
func newKeys(t *testing.T, lab *harness.Lab, bucket string, rule expRule) expKeys {
	t.Helper()
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	k := expKeys{rule: rule, inside: bucket + "/docs/key", outside: bucket + "/other/key"}
	k.older = putVersion(t, lab, k.inside, []byte(k.inside+" older"))
	k.current = putVersion(t, lab, k.inside, []byte(k.inside+" current"))
	if k.older.ID == k.current.ID {
		t.Fatalf("condition not established: both writes of %s have version %q", k.inside, k.older.ID)
	}
	k.foreign = putVersion(t, lab, k.outside, []byte("outside the rule prefix"))
	lifecycle(t, lab, bucket, rule)
	return k
}

// read sends the requests of the matrix.
func (k expKeys) read(t *testing.T, lab *harness.Lab) []expRequest {
	t.Helper()
	return []expRequest{
		query(t, lab, expRequest{Name: "plain", Path: k.inside, Version: k.current, Rule: k.rule}),
		query(t, lab, expRequest{Name: "explicit-current", Path: k.inside, Version: k.current, Rule: k.rule, Explicit: true}),
		query(t, lab, expRequest{Name: "explicit-older", Path: k.inside, Version: k.older, Rule: k.rule, Explicit: true}),
		query(t, lab, expRequest{Name: "outside-prefix", Path: k.outside, Version: k.foreign, Rule: k.rule, Outside: true}),
	}
}

// query sends r with GET and HEAD, with the version ID in the path if r is
// explicit, and adds the expiration header to r. It requires the version's
// exact bytes from GET, and the same version ID and header from both.
func query(t *testing.T, lab *harness.Lab, r expRequest) expRequest {
	t.Helper()
	v := r.Version
	if r.Explicit {
		r.Path += "?versionId=" + url.QueryEscape(v.ID)
	}
	get := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, r.Path, nil, nil)
	head := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodHead, r.Path, nil, nil)
	harness.S3Require(t, get, http.StatusOK)
	harness.S3Require(t, head, http.StatusOK)
	values, present := get.Headers["X-Amz-Expiration"]
	r.Header, r.Present = strings.Join(values, ","), present
	headValues, headPresent := head.Headers["X-Amz-Expiration"]
	id := get.Headers.Get("X-Amz-Version-Id")
	t.Logf("RGW_EXP request=%s path=%s version=%s get-expiration=%q head-expiration=%q", r.Name, r.Path, id, r.Header, strings.Join(headValues, ","))
	if !bytes.Equal(get.Body, v.Data) || id != v.ID || head.Headers.Get("X-Amz-Version-Id") != v.ID {
		t.Fatalf("condition not established: %s read version %q (%d bytes), want version %q with its exact bytes", r.Path, id, len(get.Body), v.ID)
	}
	if headPresent != present || !slices.Equal(headValues, values) {
		t.Errorf("control failed: %s: HEAD expiration %q differs from GET %q", r.Path, strings.Join(headValues, ","), r.Header)
	}
	return r
}

// putVersion writes data to path on a versioned bucket and returns its
// version ID and Last-Modified time read back with a HEAD of that version.
func putVersion(t *testing.T, lab *harness.Lab, path string, data []byte) expVersion {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, path, data, nil)
	harness.S3Require(t, r, http.StatusOK)
	id := r.Headers.Get("X-Amz-Version-Id")
	if id == "" || id == "null" {
		t.Fatalf("condition not established: %s written on a versioned bucket has version %q", path, id)
	}
	head := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodHead, path+"?versionId="+url.QueryEscape(id), nil, nil)
	harness.S3Require(t, head, http.StatusOK)
	mtime, err := http.ParseTime(head.Headers.Get("Last-Modified"))
	if err != nil {
		t.Fatalf("Last-Modified of %s version %s: %v", path, id, err)
	}
	t.Logf("RGW_EXP version path=%s id=%s mtime=%s bytes=%d", path, id, mtime.UTC().Format(time.RFC3339), len(data))
	return expVersion{ID: id, Data: data, MTime: mtime}
}

func (r expRule) xml() string {
	var b strings.Builder
	b.WriteString("<Rule><ID>" + r.ID + "</ID><Filter><Prefix>" + r.Prefix + "</Prefix></Filter><Status>Enabled</Status>")
	if r.ExpirationDays > 0 {
		fmt.Fprintf(&b, "<Expiration><Days>%d</Days></Expiration>", r.ExpirationDays)
	}
	if r.NoncurrentDays > 0 {
		fmt.Fprintf(&b, "<NoncurrentVersionExpiration><NoncurrentDays>%d</NoncurrentDays></NoncurrentVersionExpiration>", r.NoncurrentDays)
	}
	b.WriteString("</Rule>")
	return b.String()
}

// lifecycle installs rules on bucket and requires that the read-back
// configuration holds exactly these rules and actions.
func lifecycle(t *testing.T, lab *harness.Lab, bucket string, rules ...expRule) {
	t.Helper()
	var body strings.Builder
	body.WriteString(`<LifecycleConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	for _, r := range rules {
		body.WriteString(r.xml())
	}
	body.WriteString("</LifecycleConfiguration>")
	digest := md5.Sum([]byte(body.String()))
	headers := http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(digest[:])}}
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+"?lifecycle", []byte(body.String()), headers), http.StatusOK)

	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, bucket+"?lifecycle", nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	var readBack struct {
		Rules []struct {
			ID         string `xml:"ID"`
			Prefix     string `xml:"Filter>Prefix"`
			Status     string `xml:"Status"`
			Expiration *struct {
				Days int `xml:"Days"`
			} `xml:"Expiration"`
			Noncurrent *struct {
				Days int `xml:"NoncurrentDays"`
			} `xml:"NoncurrentVersionExpiration"`
		} `xml:"Rule"`
	}
	if err := xml.Unmarshal(r.Body, &readBack); err != nil || len(readBack.Rules) != len(rules) {
		t.Fatalf("condition not established: lifecycle of %s read back %d rules (%v)", bucket, len(readBack.Rules), err)
	}
	for i, want := range rules {
		got := readBack.Rules[i]
		expiration, noncurrent := 0, 0
		if got.Expiration != nil {
			expiration = got.Expiration.Days
		}
		if got.Noncurrent != nil {
			noncurrent = got.Noncurrent.Days
		}
		t.Logf("RGW_EXP lifecycle bucket=%s rule=%s prefix=%q status=%s expiration-days=%d noncurrent-days=%d", bucket, got.ID, got.Prefix, got.Status, expiration, noncurrent)
		if got.ID != want.ID || got.Prefix != want.Prefix || got.Status != "Enabled" || expiration != want.ExpirationDays || noncurrent != want.NoncurrentDays {
			t.Fatalf("condition not established: lifecycle rule %d of %s reads back %+v, want %+v", i, bucket, got, want)
		}
	}
}
