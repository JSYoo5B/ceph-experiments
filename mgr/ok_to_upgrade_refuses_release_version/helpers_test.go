package ok_to_upgrade_refuses_release_version

import "testing"

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		code int
		out  string
		want answer
	}{
		{0, `{"ok_to_upgrade":true}`, report},
		{16, `{"ok_to_upgrade":false} Error EBUSY: unsafe to upgrade`, report},
		{22, "Error EINVAL: Invalid Ceph version (short) format. The format to use is", badFormat},
		{22, "Error EINVAL: invalid command", otherAnswer},
		{124, "", otherAnswer},
	} {
		if got := classify(c.code, c.out); got != c.want {
			t.Errorf("%d %q: got %d, want %d", c.code, c.out, got, c.want)
		}
	}
}
