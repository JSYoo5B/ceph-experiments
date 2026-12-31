package ok_to_upgrade_bucket_type_is_invalid_argument

import "testing"

func TestAnswer(t *testing.T) {
	const badType = `Error EINVAL: crush bucket "tc-dc" of type "datacenter" is incompatible for upgradability check; valid types are`
	for _, c := range []struct {
		answer                       answer
		report, refusesType, missing bool
	}{
		{answer{0, `{"ok_to_upgrade":true}`}, true, false, false},
		{answer{16, `{"ok_to_upgrade":false} Error EBUSY`}, true, false, false},
		{answer{22, badType}, false, true, false},
		{answer{95, badType}, false, true, false},
		{answer{2, `Error ENOENT: "tc-none" does not exist`}, false, false, true},
		{answer{22, "Error EINVAL: Invalid Ceph version (short) format."}, false, false, false},
		{answer{124, ""}, false, false, false},
	} {
		if a := c.answer; a.isReport() != c.report || a.refusesType() != c.refusesType || a.isMissing() != c.missing {
			t.Errorf("%+v: report %t, type %t, missing %t", a, a.isReport(), a.refusesType(), a.isMissing())
		}
	}
}
