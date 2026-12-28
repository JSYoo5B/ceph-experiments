package lifecycle_expiration_header_test

import (
	"testing"
	"time"
)

func TestExpHeaderParsing(t *testing.T) {
	got, err := parseExpHeader(`expiry-date="Fri, 21 Dec 2012 00:00:00 GMT", rule-id="tc-current"`)
	if err != nil || !got.Date.Equal(time.Date(2012, 12, 21, 0, 0, 0, 0, time.UTC)) || got.RuleID != "tc-current" {
		t.Fatalf("parseExpHeader = %+v, %v", got, err)
	}
	for _, value := range []string{
		"",
		`expiry-date="Fri, 21 Dec 2012 00:00:00 GMT"`,
		`expiry-date="Fri, 21 Dec 2012 00:00:01 GMT", rule-id="r"`,
		`expiry-date="2012-12-21T00:00:00Z", rule-id="r"`,
		`expiry-date="Fri, 21 Dec 2012 00:00:00 GMT", rule-id=""`,
	} {
		if _, err := parseExpHeader(value); err == nil {
			t.Errorf("parseExpHeader(%q) accepted a malformed value", value)
		}
	}
}

func TestExpExpectedRoundsToTheFollowingMidnight(t *testing.T) {
	for _, tc := range []struct {
		mtime time.Time
		days  int
		want  time.Time
	}{
		{time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC), 7, time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)},
		{time.Date(2026, 11, 7, 23, 59, 59, 0, time.UTC), 7, time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)},
		{time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC), 1, time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)},
		{time.Date(2026, 11, 7, 1, 0, 0, 0, time.FixedZone("UTC+9", 9*3600)), 7, time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)},
	} {
		if got := expExpected(tc.mtime, tc.days); !got.Equal(tc.want) {
			t.Errorf("expExpected(%s, %d) = %s, want %s", tc.mtime, tc.days, got, tc.want)
		}
	}
}

func TestJudgeExpiration(t *testing.T) {
	mtime := time.Date(2025, 1, 2, 10, 0, 0, 0, time.UTC)
	rule := expRule{ID: "rule", ExpirationDays: 7, NoncurrentDays: 90}
	noncurrent := expRule{ID: "rule", NoncurrentDays: 90}
	header := func(days int) string {
		return `expiry-date="` + expExpected(mtime, days).Format("Mon, 02 Jan 2006 15:04:05 GMT") + `", rule-id="rule"`
	}
	for _, tc := range []struct {
		name              string
		rule              expRule
		explicit, outside bool
		value             string
		symptom, invalid  bool
	}{
		{"current", rule, false, false, header(7), false, false},
		{"explicit", rule, true, false, "", false, false},
		{"no current action", noncurrent, false, false, "", false, false},
		{"outside", rule, false, true, "", false, false},
		{"wrong days", rule, false, false, header(90), true, false},
		{"explicit noncurrent", rule, true, false, header(90), true, false},
		{"noncurrent only", noncurrent, false, false, header(90), true, false},
		{"outside leak", rule, false, true, header(90), false, true},
		{"eligible missing", rule, false, false, "", false, true},
		{"malformed", rule, true, false, "invalid", false, true},
		{"unknown date", rule, false, false, header(12), false, true},
		{"unrelated rule", expRule{ID: "other", NoncurrentDays: 90}, true, false, header(90), false, true},
	} {
		got, err := judgeExpiration(expRequest{Version: expVersion{MTime: mtime}, Rule: tc.rule, Explicit: tc.explicit, Outside: tc.outside, Header: tc.value, Present: tc.value != ""})
		if (len(got) > 0) != tc.symptom || (err != nil) != tc.invalid {
			t.Errorf("%s: symptom %q, error %v", tc.name, got, err)
		}
	}
}
