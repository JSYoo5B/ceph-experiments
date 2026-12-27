package rgw_multipart_part_storage_class_test

import (
	"net/http"
	"testing"
)

// A part read passes only with the part's own length, the object's part
// count and, for a GET, the part's bytes. A 400 InvalidPart response, a whole-object length and a
// missing part count are failures.
func TestPartOK(t *testing.T) {
	part := make([]byte, 5<<20)
	good := mpRead{Method: http.MethodGet, Part: 1, Status: http.StatusPartialContent, Length: int64(len(part)), PartsCount: "2", BodyMatches: true}
	for name, test := range map[string]struct {
		read mpRead
		ok   bool
	}{
		"206 part":            {good, true},
		"200 part":            {func() mpRead { r := good; r.Status = http.StatusOK; return r }(), true},
		"head without body":   {func() mpRead { r := good; r.Method, r.BodyMatches = http.MethodHead, false; return r }(), true},
		"invalid part":        {mpRead{Method: http.MethodGet, Part: 1, Status: http.StatusBadRequest, Length: 238, Code: "InvalidPart"}, false},
		"invalid part head":   {mpRead{Method: http.MethodHead, Part: 1, Status: http.StatusBadRequest, Length: 238}, false},
		"whole-object length": {func() mpRead { r := good; r.Length = 5308416; return r }(), false},
		"no parts count":      {func() mpRead { r := good; r.PartsCount = ""; return r }(), false},
		"other bytes":         {func() mpRead { r := good; r.BodyMatches = false; return r }(), false},
	} {
		if got := partOK(test.read, part); got != test.ok {
			t.Errorf("%s: partOK(%s) = %t, want %t", name, test.read, got, test.ok)
		}
	}
}

// The out-of-range control passes only with 400 InvalidPart. Other errors leave the control inconclusive.
func TestBeyondRefused(t *testing.T) {
	refused := mpRead{Method: http.MethodGet, Part: 3, Status: http.StatusBadRequest, Length: 238, Code: "InvalidPart"}
	for name, test := range map[string]struct {
		read mpRead
		ok   bool
	}{
		"invalid part":        {refused, true},
		"access denied":       {mpRead{Method: http.MethodGet, Part: 3, Status: http.StatusForbidden, Code: "AccessDenied"}, false},
		"signature mismatch":  {mpRead{Method: http.MethodGet, Part: 3, Status: http.StatusForbidden, Code: "SignatureDoesNotMatch"}, false},
		"service unavailable": {mpRead{Method: http.MethodGet, Part: 3, Status: http.StatusServiceUnavailable, Code: "ServiceUnavailable"}, false},
		"internal error":      {mpRead{Method: http.MethodGet, Part: 3, Status: http.StatusInternalServerError, Code: "InternalError"}, false},
		"other 400":           {func() mpRead { r := refused; r.Code = "InvalidArgument"; return r }(), false},
		"400 without code":    {func() mpRead { r := refused; r.Code = ""; return r }(), false},
		"answered":            {mpRead{Method: http.MethodGet, Part: 3, Status: http.StatusPartialContent, Length: 1, PartsCount: "2"}, false},
		"head":                {func() mpRead { r := refused; r.Method = http.MethodHead; return r }(), false},
	} {
		if got := invalidPart(test.read); got != test.ok {
			t.Errorf("%s: invalidPart(%s) = %t, want %t", name, test.read, got, test.ok)
		}
	}
}

func TestJudgeParts(t *testing.T) {
	parts := [][]byte{{1}, {2, 3}}
	var good [5]mpRead
	for i := range 4 {
		good[i] = mpRead{Method: [2]string{"GET", "HEAD"}[i%2], Part: i/2 + 1, Status: 206, Length: int64(len(parts[i/2])), PartsCount: "2", BodyMatches: i%2 == 0}
	}
	good[4] = mpRead{Method: "GET", Part: 3, Status: 400, Code: "InvalidPart"}
	bad := good
	for i := range 4 {
		bad[i].Status = 400
		if i%2 == 0 {
			bad[i].Code = "InvalidPart"
		}
	}
	for _, tc := range []struct {
		cold [5]mpRead
		want int
	}{{good, 0}, {bad, 2}} {
		if got, err := judgeParts(parts, good, tc.cold); err != nil || len(got) != tc.want {
			t.Errorf("got %v %v", got, err)
		}
	}
	if _, err := judgeParts(parts, bad, bad); err == nil {
		t.Error("accepted failing STANDARD")
	}
	for name, mutate := range map[string]func(*[5]mpRead){
		"other code": func(r *[5]mpRead) { r[0].Code = "InvalidArgument" },
		"server":     func(r *[5]mpRead) { r[1].Status = 500 },
		"missing":    func(r *[5]mpRead) { r[2] = mpRead{} },
		"mixed":      func(r *[5]mpRead) { r[3] = good[3] },
		"beyond":     func(r *[5]mpRead) { r[4].Status = 403 },
		"body":       func(r *[5]mpRead) { *r = good; r[0].BodyMatches = false },
	} {
		cold := bad
		mutate(&cold)
		if _, err := judgeParts(parts, good, cold); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
