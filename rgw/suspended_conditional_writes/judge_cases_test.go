package suspended_conditional_writes_test

import "testing"

func TestCondValidator(t *testing.T) {
	for _, etag := range []string{
		`"d41d8cd98f00b204e9800998ecf8427e"`,
		`"9b2cf535f27731c974343645a3985328-1"`,
		`"9b2cf535f27731c974343645a3985328-10000"`,
	} {
		if !condValidator(etag) {
			t.Errorf("condValidator(%q) = false, want true", etag)
		}
	}
	for _, etag := range []string{
		"",
		`""`,
		"d41d8cd98f00b204e9800998ecf8427e",
		`W/"d41d8cd98f00b204e9800998ecf8427e"`,
		`"d41d8cd98f00b204e9800998ecf8427"`,
		`"D41D8CD98F00B204E9800998ECF8427E"`,
		`"9b2cf535f27731c974343645a3985328-0"`,
		`"9b2cf535f27731c974343645a3985328-"`,
		`*`,
		condWrongETag,
	} {
		if condValidator(etag) {
			t.Errorf("condValidator(%q) = true, want false", etag)
		}
	}
}

func TestJudgeWrites(t *testing.T) {
	before := condObject{Data: []byte("old"), ETag: "first", VersionID: "v1"}
	after := condObject{Data: []byte("new"), ETag: "second", VersionID: "null"}
	missing := condObject{}
	ok, failed, absent := condResult{200, ""}, condResult{412, "PreconditionFailed"}, condResult{404, "NoSuchKey"}
	for _, tc := range []struct {
		name             string
		suspended        bool
		got, want        condResult
		before, after    condObject
		symptom, invalid bool
	}{
		{"replace", true, ok, ok, before, after, false, false},
		{"wrong validator", true, failed, failed, before, before, false, false},
		{"deleted match", true, absent, absent, missing, missing, false, false},
		{"valid match refused", true, failed, ok, before, before, true, false},
		{"deleted match refused", true, failed, absent, missing, missing, true, false},
		{"create refused", true, failed, ok, missing, missing, true, false},
		{"control refused", false, failed, ok, before, before, false, true},
		{"ignored condition", true, ok, failed, before, after, false, true},
		{"wrong bytes", true, ok, ok, before, before, false, true},
		{"changed on refusal", true, failed, ok, before, after, false, true},
		{"wrong code", true, condResult{412, "Other"}, ok, before, before, false, true},
		{"server failure", true, condResult{500, "InternalError"}, ok, before, before, false, true},
	} {
		got, err := judgeWrites(condWrite{Name: tc.name, Suspended: tc.suspended, Got: tc.got, Want: tc.want, Before: tc.before, After: tc.after, Payload: after.Data})
		if (len(got) > 0) != tc.symptom || (err != nil) != tc.invalid {
			t.Errorf("%s: symptoms %q, error %v", tc.name, got, err)
		}
	}
}
