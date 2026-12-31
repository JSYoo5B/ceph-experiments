package dns_srv_reply_over_512_bytes

import "testing"

func TestFoundNoMonitor(t *testing.T) {
	const message = "unable to get monitor info from DNS SRV with service name: ceph-mon"
	for name, c := range map[string]struct {
		result result
		want   bool
	}{
		"it finds no monitor":   {result{ExitCode: 1, Output: message}, true},
		"it connects":           {result{HasStatus: true}, false},
		"the query fails":       {result{ExitCode: 1, Output: "failed for service _ceph-mon._tcp.test\n" + message}, false},
		"it times out":          {result{ExitCode: 1, Output: "timed out"}, false},
		"it connects and fails": {result{ExitCode: 1, Output: message, HasStatus: true}, false},
	} {
		if got := c.result.foundNoMonitor(); got != c.want {
			t.Errorf("%s: got %t", name, got)
		}
	}
}
