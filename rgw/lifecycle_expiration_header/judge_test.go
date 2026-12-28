package lifecycle_expiration_header_test

import (
	"fmt"
	"regexp"
	"time"
)

// expHeaderPattern is the x-amz-expiration value RGW sends:
// expiry-date="<RFC 1123 date in GMT>", rule-id="<ID>".
var expHeaderPattern = regexp.MustCompile(`^expiry-date="([^"]+)", rule-id="([^"]+)"$`)

// expHeader is a parsed x-amz-expiration value.
type expHeader struct {
	Date   time.Time
	RuleID string
}

// parseExpHeader parses an x-amz-expiration value. The date must be a
// midnight in GMT, which every Days-based expiration is.
func parseExpHeader(value string) (expHeader, error) {
	m := expHeaderPattern.FindStringSubmatch(value)
	if m == nil {
		return expHeader{}, fmt.Errorf("x-amz-expiration %q is not expiry-date=\"...\", rule-id=\"...\"", value)
	}
	date, err := time.Parse(time.RFC1123, m[1])
	if err != nil {
		return expHeader{}, fmt.Errorf("x-amz-expiration date %q: %w", m[1], err)
	}
	if date.Location().String() != "GMT" && date.Location() != time.UTC {
		return expHeader{}, fmt.Errorf("x-amz-expiration date %q is not in GMT", m[1])
	}
	date = date.UTC()
	if !date.Equal(date.Truncate(24 * time.Hour)) {
		return expHeader{}, fmt.Errorf("x-amz-expiration date %q is not a midnight", m[1])
	}
	return expHeader{Date: date, RuleID: m[2]}, nil
}

// expExpected is the expiry date of a Days rule for an object last modified
// at mtime: the midnight in UTC that follows mtime plus days, as both S3 and
// RGW round it (RGW adds days, removes the time of day and adds one day).
func expExpected(mtime time.Time, days int) time.Time {
	return mtime.UTC().Truncate(24*time.Hour).AddDate(0, 0, days+1)
}

// expVersion is one version written by the test.
type expVersion struct {
	ID    string
	Data  []byte
	MTime time.Time
}

// expRule is one lifecycle rule of the case; a zero day count leaves the
// action out.
type expRule struct {
	ID             string
	Prefix         string
	ExpirationDays int
	NoncurrentDays int
}

// expRequest is one GET and HEAD of the matrix with the header that it returned.
type expRequest struct {
	Name    string
	Path    string
	Version expVersion
	// Rule is the lifecycle rule of the bucket.
	Rule expRule
	// Explicit means that the request names the version, Outside that the rule
	// does not cover the key.
	Explicit, Outside bool
	Header            string
	Present           bool
}

// judgeExpiration returns a symptom for each request that announces the
// noncurrent schedule. The header must be there for a request without a version
// ID if the rule expires current versions, and never outside the prefix. A header
// with another rule or date is an error.
func judgeExpiration(requests ...expRequest) ([]string, error) {
	var symptoms []string
	for _, r := range requests {
		rule := r.Rule
		eligible := !r.Explicit && !r.Outside && rule.ExpirationDays > 0
		if !r.Present {
			if eligible {
				return nil, fmt.Errorf("missing expiration for %s", r.Path)
			}
			continue
		}
		if r.Outside {
			return nil, fmt.Errorf("expiration outside prefix: %s", r.Path)
		}
		h, err := parseExpHeader(r.Header)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.Path, err)
		}
		if h.RuleID != rule.ID {
			return nil, fmt.Errorf("%s: unexpected rule %q", r.Path, h.RuleID)
		}
		if eligible && h.Date.Equal(expExpected(r.Version.MTime, rule.ExpirationDays)) {
			continue
		}
		if rule.NoncurrentDays == 0 || !h.Date.Equal(expExpected(r.Version.MTime, rule.NoncurrentDays)) {
			return nil, fmt.Errorf("%s: unexplained expiration %q", r.Path, r.Header)
		}
		symptoms = append(symptoms, fmt.Sprintf("%s reports %d noncurrent days", r.Path, rule.NoncurrentDays))
	}
	return symptoms, nil
}
