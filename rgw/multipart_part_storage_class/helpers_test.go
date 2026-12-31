package multipart_part_storage_class

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func TestPartRead(t *testing.T) {
	answer := func(status int, length, parts, body string) harness.S3Response {
		return harness.S3Response{Code: status, Body: []byte(body), Headers: http.Header{"Content-Length": {length}, "X-Amz-Mp-Parts-Count": {parts}}}
	}
	get, head := answer(206, "4", "2", "part"), answer(206, "4", "2", "")
	invalid := answer(400, "238", "", "<Error><Code>InvalidPart</Code></Error>")
	for name, c := range map[string]struct {
		read          partRead
		part, invalid bool
	}{
		"the part":                   {partRead{get, head}, true, false},
		"with the status 200":        {partRead{answer(200, "4", "2", "part"), answer(200, "4", "2", "")}, true, false},
		"invalid":                    {partRead{invalid, answer(400, "238", "", "")}, false, true},
		"only GET is invalid":        {partRead{invalid, head}, false, false},
		"only HEAD is invalid":       {partRead{get, answer(400, "238", "", "")}, false, false},
		"HEAD has a server error":    {partRead{invalid, answer(500, "238", "", "")}, false, false},
		"another code":               {partRead{answer(400, "238", "", "<Error><Code>InvalidArgument</Code></Error>"), answer(400, "238", "", "")}, false, false},
		"no code":                    {partRead{answer(400, "0", "", ""), answer(400, "0", "", "")}, false, false},
		"no access":                  {partRead{answer(403, "238", "", "<Error><Code>AccessDenied</Code></Error>"), answer(403, "238", "", "")}, false, false},
		"other bytes":                {partRead{answer(206, "4", "2", "trap"), head}, false, false},
		"HEAD has the whole length":  {partRead{get, answer(206, "8", "2", "")}, false, false},
		"GET has no number of parts": {partRead{answer(206, "4", "", "part"), head}, false, false},
	} {
		if part, invalid := c.read.is([]byte("part")), c.read.isInvalid(); part != c.part || invalid != c.invalid {
			t.Errorf("%s: got part %t, invalid %t", name, part, invalid)
		}
	}
}
