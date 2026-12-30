package dns_srv_reply_over_512_bytes_test

import "testing"

func TestJudge(t *testing.T) {
	const message = "unable to get monitor info from DNS SRV with service name: ceph-mon"
	for name, c := range map[string]struct {
		result                result
		reproduced, wantError bool
	}{
		"it connects":              {result{HasStatus: true}, false, false},
		"it finds no monitor":      {result{ExitCode: 1, Output: message}, true, false},
		"the query fails":          {result{ExitCode: 1, Output: "failed for service _ceph-mon._tcp.test\n" + message}, false, true},
		"it times out":             {result{ExitCode: 1, Output: "timed out"}, false, true},
		"it connects and fails":    {result{ExitCode: 1, Output: message, HasStatus: true}, false, true},
		"it succeeds with nothing": {result{}, false, true},
	} {
		symptoms, err := judge(c.result)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
