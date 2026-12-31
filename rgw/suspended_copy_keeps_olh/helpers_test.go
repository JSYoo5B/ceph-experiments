package suspended_copy_keeps_olh

import (
	"strings"
	"testing"
)

func TestCrashInRequest(t *testing.T) {
	const (
		served  = "====== starting new request req=0x1 =====\n====== req done req=0x1 op status=0 http_status=204 ======\n"
		started = "====== starting new request req=0x2 =====\n"
		thrown  = "terminate called after throwing an instance of 'x'\n"
		signal  = "*** Caught signal (Aborted) **\n in thread"
	)
	for name, c := range map[string]struct {
		log  string
		want bool
	}{
		"in a request":         {served + started + thrown + signal, true},
		"in the first request": {started + thrown + signal, true},
		"after a request":      {served + thrown + signal + started, false},
		"no signal":            {served + started, false},
		"another signal":       {served + started + "*** Caught signal (Segmentation fault) **", false},
	} {
		if got := crashInRequest(c.log); (got != "") != c.want || c.want && !strings.Contains(got, thrown) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestDecodeError(t *testing.T) {
	for log, want := range map[string]bool{
		"terminate called after throwing an instance of 'ceph::buffer::v15_2_0::end_of_buffer'": true,
		"terminate called after throwing an instance of 'std::bad_alloc'":                       false,
		"": false,
	} {
		if got := decodeError.MatchString(log); got != want {
			t.Errorf("%q: got %t", log, got)
		}
	}
}
