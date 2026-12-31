package create_crashes_client_when_async_dirops_disabled

import "testing"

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
