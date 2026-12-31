package lifecycle_expiration_header

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// requestedVersion is the version whose ID a request has.
type requestedVersion string

const (
	none    requestedVersion = "none"
	current requestedVersion = "current"
	older   requestedVersion = "older"
)

// objectVersion is one version written by the test.
type objectVersion struct {
	ID    string
	Data  []byte
	MTime time.Time
}

// putTwoVersions writes the older and then the current version of the object.
func putTwoVersions(lab *harness.Lab, path string) map[requestedVersion]objectVersion {
	lab.T.Helper()
	versions := map[requestedVersion]objectVersion{}
	for _, v := range []requestedVersion{older, current} {
		versions[v] = putVersion(lab, path, []byte(path+" "+string(v)))
	}
	if versions[older].ID == versions[current].ID {
		lab.T.Fatalf("condition not established: both writes of %s have the version %q", path, versions[older].ID)
	}
	return versions
}

// putVersion writes data to path on a versioned bucket and returns its
// version ID and Last-Modified time read back with a HEAD of that version.
func putVersion(lab *harness.Lab, path string, data []byte) objectVersion {
	t := lab.T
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
	t.Logf("version path=%s id=%s mtime=%s bytes=%d", path, id, mtime.UTC().Format(time.RFC3339), len(data))
	return objectVersion{ID: id, Data: data, MTime: mtime}
}

// expiration is what x-amz-expiration announces: the rule and the day at whose start it
// expires the object. It is empty without the header.
type expiration struct{ RuleID, Day string }

// expirationAfter is the expiration of v by the rule after a number of days. Zero days are
// no expiration.
func expirationAfter(v objectVersion, days int) expiration {
	if days == 0 {
		return expiration{}
	}
	return expiration{RuleID: ruleID, Day: expiryDate(v.MTime, days).Format(time.DateOnly)}
}

// expiryDate is the expiry date of a Days rule for an object last modified
// at mtime: the midnight in UTC that follows mtime plus days, as both S3 and
// RGW round it (RGW adds days, removes the time of day and adds one day).
func expiryDate(mtime time.Time, days int) time.Time {
	return mtime.UTC().Truncate(24*time.Hour).AddDate(0, 0, days+1)
}

func requireExpiration(t *testing.T, got, want expiration) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: the header announces %+v, want %+v", got, want)
	}
}

// readExpiration reads the object with GET and HEAD and returns what the header announces.
// Both must find the version v, GET with its exact bytes, and have the same header.
func readExpiration(lab *harness.Lab, path string, requested requestedVersion, v objectVersion) expiration {
	t := lab.T
	t.Helper()
	if requested != none {
		path += "?versionId=" + url.QueryEscape(v.ID)
	}
	get := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, path, nil, nil)
	head := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodHead, path, nil, nil)
	harness.S3Require(t, get, http.StatusOK)
	harness.S3Require(t, head, http.StatusOK)
	values, present := get.Headers["X-Amz-Expiration"]
	headValues, headPresent := head.Headers["X-Amz-Expiration"]
	id := get.Headers.Get("X-Amz-Version-Id")
	t.Logf("read path=%s version=%s get-expiration=%q head-expiration=%q", path, id, values, headValues)
	if !bytes.Equal(get.Body, v.Data) || id != v.ID || head.Headers.Get("X-Amz-Version-Id") != v.ID {
		t.Fatalf("condition not established: %s read version %q (%d bytes), want version %q with its exact bytes", path, id, len(get.Body), v.ID)
	}
	if headPresent != present || !slices.Equal(headValues, values) {
		t.Fatalf("control not established: %s: HEAD has the expiration %q, and GET %q", path, headValues, values)
	}
	if !present {
		return expiration{}
	}
	e, err := parseHeader(strings.Join(values, ","))
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return e
}

// headerPattern is the x-amz-expiration value RGW sends:
// expiry-date="<RFC 1123 date in GMT>", rule-id="<ID>".
var headerPattern = regexp.MustCompile(`^expiry-date="([^"]+)", rule-id="([^"]+)"$`)

// parseHeader parses an x-amz-expiration value. The date must be a
// midnight in GMT, which every Days-based expiration is.
func parseHeader(value string) (expiration, error) {
	m := headerPattern.FindStringSubmatch(value)
	if m == nil {
		return expiration{}, fmt.Errorf("x-amz-expiration %q is not expiry-date=\"...\", rule-id=\"...\"", value)
	}
	date, err := time.Parse(time.RFC1123, m[1])
	if err != nil {
		return expiration{}, fmt.Errorf("x-amz-expiration date %q: %w", m[1], err)
	}
	if date.Location().String() != "GMT" && date.Location() != time.UTC {
		return expiration{}, fmt.Errorf("x-amz-expiration date %q is not in GMT", m[1])
	}
	date = date.UTC()
	if !date.Equal(date.Truncate(24 * time.Hour)) {
		return expiration{}, fmt.Errorf("x-amz-expiration date %q is not a midnight", m[1])
	}
	return expiration{RuleID: m[2], Day: date.Format(time.DateOnly)}, nil
}
