package zero_length_sync_read_aborts_libcephfs

import "testing"

func TestNewResult(t *testing.T) {
	for name, c := range map[string]struct {
		code   int
		output string
		want   result
	}{
		"it returns":               {0, "unflushed\n0\n", returned(0)},
		"it returns data":          {0, "unflushed\n1\n", returned(1)},
		"it aborts":                {134, "unflushed\nStriper.cc: 186: FAILED ceph_assert(len > 0)\n\n ceph version\n", abortedWithoutLength},
		"it aborts elsewhere":      {134, "unflushed\nClient.cc: 1: FAILED ceph_assert(in)\n", result{ExitCode: 134, Unflushed: true, Assertion: "in"}},
		"it aborts with no reason": {134, "unflushed\n", result{ExitCode: 134, Unflushed: true}},
		"it raises an error":       {1, "unflushed\nTraceback", result{ExitCode: 1, Unflushed: true, Output: "Traceback"}},
		"it had nothing to flush":  {0, "0\n", result{Output: "0"}},
		"it aborts with nothing":   {134, "Striper.cc: 186: FAILED ceph_assert(len > 0)\n", result{ExitCode: 134, Assertion: "len > 0"}},
	} {
		if got := newResult(c.code, c.output); got != c.want {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
}
