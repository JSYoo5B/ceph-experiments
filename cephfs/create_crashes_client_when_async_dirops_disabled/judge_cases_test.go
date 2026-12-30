package create_crashes_client_when_async_dirops_disabled_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"abort":                   {observation{0, "ECONNABORTED", false, true, true}, true, false},
		"abort after some files":  {observation{7, "ENOTCONN", false, true, true}, true, false},
		"abort for another cause": {observation{0, "ECONNABORTED", false, true, false}, false, true},
		"all files":               {observation{files, "", true, false, false}, false, false},
		"error without abort":     {observation{0, "EIO", true, false, false}, false, true},
		"end without abort":       {observation{0, "ENOTCONN", false, false, false}, false, true},
		"abort after all files":   {observation{files, "", false, true, true}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}

func TestUndecoded(t *testing.T) {
	const thrown = "terminate called after throwing an instance of 'ceph::buffer::v15_2_0::malformed_input'\n"
	for log, want := range map[string]bool{
		thrown + "  what():  void openc_response_t::decode(ceph::buffer::v15_2_0::list::const_iterator&) no longer understand old encoding version 1 < 5: Malformed input [buffer:3]\n": true,
		thrown + "  what():  void InodeStat::decode(ceph::buffer::v15_2_0::list::const_iterator&, uint64_t): Malformed input [buffer:3]\n":                                              false,
		"client/Client.cc: 1: FAILED ceph_assert(in)\n*** Caught signal (Aborted) **\n openc_response_t::decode\n":                                                                      false,
	} {
		if got := undecoded.MatchString(log); got != want {
			t.Errorf("%q: got %t", log, got)
		}
	}
}
