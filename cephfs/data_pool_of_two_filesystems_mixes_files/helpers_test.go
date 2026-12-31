package data_pool_of_two_filesystems_mixes_files

import "testing"

func TestRefusedAsUsed(t *testing.T) {
	for message, want := range map[string]bool{
		"Error EINVAL: RADOS pool 'data-b' is already used by filesystem 'fs-b' as a 'data' pool for application 'cephfs'\n": true,
		"Error EINVAL: RADOS pool 'data-c' is already used by filesystem 'fs-b' as a 'data' pool for application 'cephfs'\n": false,
		"Error EINVAL: RADOS pool 'data-b' has another non-CephFS application enabled.\n":                                    false,
		"": false,
	} {
		if got := refusedAsUsed(message, "data-b"); got != want {
			t.Errorf("%q: got %t", message, got)
		}
	}
}
