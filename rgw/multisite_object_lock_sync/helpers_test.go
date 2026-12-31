package multisite_object_lock_sync

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestParseLockConfig(t *testing.T) {
	const (
		prefix = "<ObjectLockConfiguration><ObjectLockEnabled>Enabled</ObjectLockEnabled>"
		rule   = "<Rule><DefaultRetention><Mode>GOVERNANCE</Mode><Days>1</Days></DefaultRetention></Rule>"
		suffix = "</ObjectLockConfiguration>"
	)
	changed := func(from, to string) string { return prefix + strings.Replace(rule, from, to, 1) + suffix }
	governance := lockConfig{Enabled: true, Mode: "GOVERNANCE", Days: 1}
	for name, test := range map[string]struct {
		body    string
		want    lockConfig
		wantErr bool
	}{
		"what the case sends": {string(governance.document()), governance, false},
		"years":               {string(lockConfig{Mode: "COMPLIANCE", Years: 2}.document()), lockConfig{Enabled: true, Mode: "COMPLIANCE", Years: 2}, false},
		// Formatting is not meaning.
		"indented, with a declaration": {"<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<ObjectLockConfiguration xmlns=\"http://s3.amazonaws.com/doc/2006-03-01/\">\n  <ObjectLockEnabled>Enabled</ObjectLockEnabled>\n  <Rule>\n    <DefaultRetention>\n      <Mode>GOVERNANCE</Mode>\n      <Days>1</Days>\n    </DefaultRetention>\n  </Rule>\n</ObjectLockConfiguration>\n", governance, false},
		"no namespace":                 {"<ObjectLockConfiguration><ObjectLockEnabled>Enabled</ObjectLockEnabled><Rule><DefaultRetention><Days>1</Days><Mode>GOVERNANCE</Mode></DefaultRetention></Rule></ObjectLockConfiguration>", governance, false},
		"enabled without a rule":       {"<ObjectLockConfiguration><ObjectLockEnabled>Enabled</ObjectLockEnabled></ObjectLockConfiguration>", lockConfig{Enabled: true}, false},
		"empty rule":                   {"<ObjectLockConfiguration><ObjectLockEnabled>Enabled</ObjectLockEnabled><Rule></Rule></ObjectLockConfiguration>", lockConfig{Enabled: true}, false},
		"nothing enabled":              {"<ObjectLockConfiguration></ObjectLockConfiguration>", lockConfig{}, false},
		"another state":                {"<ObjectLockConfiguration><ObjectLockEnabled>Disabled</ObjectLockEnabled></ObjectLockConfiguration>", lockConfig{}, true},
		"an error document":            {"<Error><Code>AccessDenied</Code></Error>", lockConfig{}, true},
		"not XML":                      {"{}", lockConfig{}, true},
		"empty":                        {"", lockConfig{}, true},
		// An unknown or ambiguous layout does not show that the retention is missing.
		"unknown rule":            {prefix + "<Rules><Retention><Mode>GOVERNANCE</Mode></Retention></Rules>" + suffix, lockConfig{}, true},
		"unknown retention":       {prefix + "<Rule><Retention/></Rule>" + suffix, lockConfig{}, true},
		"two configurations":      {prefix + suffix + prefix + suffix, lockConfig{}, true},
		"enabled twice":           {prefix + "<ObjectLockEnabled>Enabled</ObjectLockEnabled>" + suffix, lockConfig{}, true},
		"two rules":               {prefix + rule + rule + suffix, lockConfig{}, true},
		"two retentions":          {prefix + "<Rule><DefaultRetention/><DefaultRetention/></Rule>" + suffix, lockConfig{}, true},
		"two modes":               {changed("<Mode>", "<Mode>COMPLIANCE</Mode><Mode>"), lockConfig{}, true},
		"both periods":            {changed("<Days>", "<Years>1</Years><Days>"), lockConfig{}, true},
		"negative period":         {changed(">1<", ">-1<"), lockConfig{}, true},
		"zero period":             {changed(">1<", ">0<"), lockConfig{}, true},
		"period without a number": {changed(">1<", ">two<"), lockConfig{}, true},
		"no period":               {changed("<Days>1</Days>", ""), lockConfig{}, true},
		"unknown mode":            {changed("GOVERNANCE", "UNKNOWN"), lockConfig{}, true},
		"nested mode":             {changed("<Mode>", "<Mode><Unexpected/>"), lockConfig{}, true},
		"foreign namespace":       {changed("<Rule>", "<Rule xmlns=\"urn:other\">"), lockConfig{}, true},
	} {
		got, err := parseLockConfig([]byte(test.body))
		if (err != nil) != test.wantErr || got != test.want {
			t.Errorf("%s: %+v, %v; want %+v, error %t", name, got, err, test.want, test.wantErr)
		}
	}
}

func TestLockRead(t *testing.T) {
	want := lockConfig{Enabled: true, Mode: "GOVERNANCE", Days: 1}
	failure := func(code string) string { return "<Error><Code>" + code + "</Code></Error>" }
	for name, c := range map[string]struct {
		status                int
		body                  string
		err                   error
		isConfig, has, absent bool
	}{
		"the configuration":      {http.StatusOK, string(want.document()), nil, true, true, false},
		"another period":         {http.StatusOK, string(lockConfig{Mode: "GOVERNANCE", Days: 2}.document()), nil, true, false, false},
		"years for days":         {http.StatusOK, string(lockConfig{Mode: "GOVERNANCE", Years: 1}.document()), nil, true, false, false},
		"enabled without a rule": {http.StatusOK, "<ObjectLockConfiguration><ObjectLockEnabled>Enabled</ObjectLockEnabled></ObjectLockConfiguration>", nil, true, false, false},
		"no configuration":       {http.StatusNotFound, failure("ObjectLockConfigurationNotFoundError"), nil, false, false, true},
		"no bucket":              {http.StatusNotFound, failure("NoSuchBucket"), nil, false, false, false},
		"404 without a code":     {http.StatusNotFound, "", nil, false, false, false},
		"access denied":          {http.StatusForbidden, failure("AccessDenied"), nil, false, false, false},
		"an unknown body":        {http.StatusOK, "", nil, false, false, false},
		"a lost connection":      {http.StatusOK, string(want.document()), errors.New("reset"), false, false, false},
	} {
		r := newLockRead(c.status, []byte(c.body), c.err)
		if r.isConfig() != c.isConfig || r.has(want) != c.has || r.absent() != c.absent {
			t.Errorf("%s: %+v: isConfig %t, has %t, absent %t", name, r, r.isConfig(), r.has(want), r.absent())
		}
	}
}
