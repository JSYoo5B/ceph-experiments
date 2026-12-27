package rgw_lifecycle_expiration_header_test

import (
	"bytes"
	"context"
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

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

type expCase struct {
	ctx    context.Context
	client harness.S3HTTPClient
}

func (c expCase) signed(t *testing.T, ctx context.Context, method, path string, payload []byte, headers http.Header) harness.RGWBackendResponse {
	t.Helper()
	return harness.RGWBackendSigned(t, ctx, c.client, "s3", method, path, payload, headers)
}

// expVersion is one version written by the test.
type expVersion struct {
	ID    string
	Data  []byte
	MTime time.Time
}

// putVersion writes data to path on a versioned bucket and returns its
// version ID and Last-Modified time read back with a HEAD of that version.
func (c expCase) putVersion(t *testing.T, path string, data []byte) expVersion {
	t.Helper()
	r := c.signed(t, c.ctx, http.MethodPut, path, data, nil)
	harness.RGWBackendRequire(t, r, http.StatusOK)
	id := r.Headers.Get("X-Amz-Version-Id")
	if id == "" || id == "null" {
		t.Fatalf("condition not established: %s written on a versioned bucket has version %q", path, id)
	}
	head := c.signed(t, c.ctx, http.MethodHead, path+"?versionId="+url.QueryEscape(id), nil, nil)
	harness.RGWBackendRequire(t, head, http.StatusOK)
	mtime, err := http.ParseTime(head.Headers.Get("Last-Modified"))
	if err != nil {
		t.Fatalf("Last-Modified of %s version %s: %v", path, id, err)
	}
	t.Logf("RGW_EXP version path=%s id=%s mtime=%s bytes=%d", path, id, mtime.UTC().Format(time.RFC3339), len(data))
	return expVersion{ID: id, Data: data, MTime: mtime}
}

// expRule is one lifecycle rule of the case; a zero day count leaves the
// action out.
type expRule struct {
	ID             string
	Prefix         string
	ExpirationDays int
	NoncurrentDays int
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
func (c expCase) lifecycle(t *testing.T, bucket string, rules ...expRule) {
	t.Helper()
	var body strings.Builder
	body.WriteString(`<LifecycleConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	for _, r := range rules {
		body.WriteString(r.xml())
	}
	body.WriteString("</LifecycleConfiguration>")
	digest := md5.Sum([]byte(body.String()))
	headers := http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(digest[:])}}
	harness.RGWBackendRequire(t, c.signed(t, c.ctx, http.MethodPut, bucket+"?lifecycle", []byte(body.String()), headers), http.StatusOK)

	r := c.signed(t, c.ctx, http.MethodGet, bucket+"?lifecycle", nil, nil)
	harness.RGWBackendRequire(t, r, http.StatusOK)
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

// expRequest is one GET or HEAD of the matrix.
type expRequest struct {
	Name      string
	Path      string
	Version   expVersion
	Header    string
	Present   bool
	VersionID string
}

// query reads path, optionally at an explicit version, with GET and HEAD.
// It requires the version's exact bytes from GET, the same version ID and
// expiration header from both, and returns the GET's header.
func (c expCase) query(t *testing.T, name, path string, explicit bool, v expVersion) expRequest {
	t.Helper()
	target := path
	if explicit {
		target += "?versionId=" + url.QueryEscape(v.ID)
	}
	get := c.signed(t, c.ctx, http.MethodGet, target, nil, nil)
	head := c.signed(t, c.ctx, http.MethodHead, target, nil, nil)
	harness.RGWBackendRequire(t, get, http.StatusOK)
	harness.RGWBackendRequire(t, head, http.StatusOK)
	values, present := get.Headers["X-Amz-Expiration"]
	r := expRequest{Name: name, Path: target, Version: v, Header: strings.Join(values, ","), Present: present, VersionID: get.Headers.Get("X-Amz-Version-Id")}
	headValues, headPresent := head.Headers["X-Amz-Expiration"]
	t.Logf("RGW_EXP request=%s path=%s version=%s get-expiration=%q head-expiration=%q", name, target, r.VersionID, r.Header, strings.Join(headValues, ","))
	if !bytes.Equal(get.Body, v.Data) || r.VersionID != v.ID || head.Headers.Get("X-Amz-Version-Id") != v.ID {
		t.Fatalf("condition not established: %s read version %q (%d bytes), want version %q with its exact bytes", target, r.VersionID, len(get.Body), v.ID)
	}
	if headPresent != present || !slices.Equal(headValues, values) {
		t.Errorf("control failed: %s: HEAD expiration %q differs from GET %q", target, strings.Join(headValues, ","), r.Header)
	}
	return r
}

func expirationSymptom(r expRequest, rule expRule, explicit, outside bool) (string, error) {
	eligible := !explicit && !outside && rule.ExpirationDays > 0
	if !r.Present {
		if eligible {
			return "", fmt.Errorf("missing expiration for %s", r.Path)
		}
		return "", nil
	}
	if outside {
		return "", fmt.Errorf("expiration outside prefix: %s", r.Path)
	}
	h, err := parseExpHeader(r.Header)
	if err != nil {
		return "", err
	}
	if h.RuleID != rule.ID {
		return "", fmt.Errorf("unexpected rule %q", h.RuleID)
	}
	if eligible && h.Date.Equal(expExpected(r.Version.MTime, rule.ExpirationDays)) {
		return "", nil
	}
	if rule.NoncurrentDays == 0 || !h.Date.Equal(expExpected(r.Version.MTime, rule.NoncurrentDays)) {
		return "", fmt.Errorf("unexplained expiration %q", r.Header)
	}
	return fmt.Sprintf("%s reports %d noncurrent days", r.Path, rule.NoncurrentDays), nil
}

func TestRGWLifecycleExpirationHeader(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	cluster, _ := harness.NewSingleImageCluster(t, ceph.Run, image, ceph.WithClusterConfig(ceph.ClusterConfig{}.WithOSDCount(1)))
	const noncurrentOnly, both = "/tc-exp-noncurrent-only", "/tc-exp-current-and-noncurrent"
	_, client := harness.RGWVersionBuckets(t, ctx, cluster, noncurrentOnly, both)
	c := expCase{ctx: ctx, client: client}
	// writeKey writes two versions of bucket/docs/key and returns the older
	// and the current one.
	writeKey := func(t *testing.T, bucket string) (string, expVersion, expVersion) {
		t.Helper()
		harness.RGWSetVersioning(t, ctx, client, bucket, "Enabled")
		path := bucket + "/docs/key"
		older := c.putVersion(t, path, []byte(path+" older"))
		current := c.putVersion(t, path, []byte(path+" current"))
		if older.ID == current.ID {
			t.Fatalf("condition not established: both writes of %s have version %q", path, older.ID)
		}
		return path, older, current
	}

	var symptoms []string
	for _, rule := range []expRule{
		{ID: "tc-noncurrent-only", Prefix: "docs/", NoncurrentDays: 30},
		{ID: "tc-current-and-noncurrent", Prefix: "docs/", ExpirationDays: 7, NoncurrentDays: 90},
	} {
		bucket := noncurrentOnly
		if rule.ExpirationDays != 0 {
			bucket = both
		}
		path, older, current := writeKey(t, bucket)
		outside := c.putVersion(t, bucket+"/other/key", []byte("outside the rule prefix"))
		c.lifecycle(t, bucket, rule)
		check := func(name, target string, explicit bool, v expVersion) {
			t.Helper()
			r := c.query(t, name, target, explicit, v)
			symptom, err := expirationSymptom(r, rule, explicit, target != path)
			if err != nil {
				t.Fatalf("%s: %v", r.Path, err)
			}
			if symptom != "" {
				symptoms = append(symptoms, symptom)
			}
		}
		check("plain", path, false, current)
		check("explicit-current", path, true, current)
		check("explicit-older", path, true, older)
		check("outside-prefix", bucket+"/other/key", false, outside)
	}
	if t.Failed() {
		return
	}
	experiment.Report(t, "rgw_lifecycle_expiration_header", image, symptoms)
}
