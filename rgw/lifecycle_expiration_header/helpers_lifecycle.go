package lifecycle_expiration_header

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// ruleID is the ID of the only rule of each bucket.
const ruleID = "tc-rule"

// rule is one lifecycle rule. A zero day count leaves the action out.
type rule struct {
	ID             string
	Prefix         string
	ExpirationDays int
	NoncurrentDays int
}

func (r rule) xml() string {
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

// setLifecycle installs the rule on the bucket and requires that the read-back
// configuration holds exactly this rule and its actions.
func setLifecycle(lab *harness.Lab, bucket string, want rule) {
	t := lab.T
	t.Helper()
	body := `<LifecycleConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/">` + want.xml() + "</LifecycleConfiguration>"
	digest := md5.Sum([]byte(body))
	headers := http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(digest[:])}}
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?lifecycle", []byte(body), headers), http.StatusOK)

	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"?lifecycle", nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	var readBack struct {
		Rules []struct {
			ID         string `xml:"ID"`
			Prefix     string `xml:"Filter>Prefix"`
			Status     string `xml:"Status"`
			Expiration struct {
				Days int `xml:"Days"`
			} `xml:"Expiration"`
			Noncurrent struct {
				Days int `xml:"NoncurrentDays"`
			} `xml:"NoncurrentVersionExpiration"`
		} `xml:"Rule"`
	}
	if err := xml.Unmarshal(r.Body, &readBack); err != nil || len(readBack.Rules) != 1 {
		t.Fatalf("condition not established: lifecycle of %s read back %d rules (%v)", bucket, len(readBack.Rules), err)
	}
	read := readBack.Rules[0]
	got := rule{ID: read.ID, Prefix: read.Prefix, ExpirationDays: read.Expiration.Days, NoncurrentDays: read.Noncurrent.Days}
	t.Logf("lifecycle bucket=%s status=%s rule=%+v", bucket, read.Status, got)
	if got != want || read.Status != "Enabled" {
		t.Fatalf("condition not established: the lifecycle rule of %s reads back %s %+v, want %+v", bucket, read.Status, got, want)
	}
}
