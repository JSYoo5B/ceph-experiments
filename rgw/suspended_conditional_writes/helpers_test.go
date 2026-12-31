package suspended_conditional_writes

import "testing"

func TestValidETag(t *testing.T) {
	for etag, want := range map[string]bool{
		`"d41d8cd98f00b204e9800998ecf8427e"`:       true,
		`"9b2cf535f27731c974343645a3985328-1"`:     true,
		`"9b2cf535f27731c974343645a3985328-10000"`: true,
		"":                                     false,
		`""`:                                   false,
		"d41d8cd98f00b204e9800998ecf8427e":     false,
		`W/"d41d8cd98f00b204e9800998ecf8427e"`: false,
		`"d41d8cd98f00b204e9800998ecf8427"`:    false,
		`"D41D8CD98F00B204E9800998ECF8427E"`:   false,
		`"9b2cf535f27731c974343645a3985328-0"`: false,
		`"9b2cf535f27731c974343645a3985328-"`:  false,
		"*":                                    false,
		wrongETag:                              false,
	} {
		if got := validETag(etag); got != want {
			t.Errorf("%q: got %t, want %t", etag, got, want)
		}
	}
}
