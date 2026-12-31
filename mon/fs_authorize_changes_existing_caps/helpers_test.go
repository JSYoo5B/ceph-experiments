package fs_authorize_changes_existing_caps

import "testing"

func TestHas(t *testing.T) {
	const list = "allow rw pool=tc-own namespace=tc-space, allow rw tag cephfs data=tc-fs"
	if !has(list, osdCaps) || !has(list, "allow rw tag cephfs data=tc-fs") {
		t.Error("does not find a grant of the list")
	}
	if has(list, "allow rw") {
		t.Error("finds a grant that is only a part of another one")
	}
}
