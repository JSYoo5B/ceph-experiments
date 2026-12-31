package retained_snapshot_full_pool

import (
	"encoding/json"
	"testing"
)

func TestContent(t *testing.T) {
	if got := len(content("live content")); got != fileBytes {
		t.Errorf("%d bytes, want %d", got, fileBytes)
	}
	if digest("live content") == digest("snapshot content") {
		t.Error("the two contents are the same")
	}
}

func TestReportedErrno(t *testing.T) {
	for stderr, want := range map[string]string{
		"Error ENOENT: mount path missing for subvolume 'retained-full'\n":                      "ENOENT",
		"2026-01-01T00:00:00.000+0000 7f0000000000 -1 warning\nError EINVAL: Traceback (most\n": "EINVAL",
		"Error EVERYTHING is wrong: no\n":                                                       "",
		"Error connecting to cluster: TimedOut\n":                                               "",
		"": "",
	} {
		if got := reportedErrno(stderr); got != want {
			t.Errorf("%q: got %q, want %q", stderr, got, want)
		}
	}
}

func TestNumber(t *testing.T) {
	for document, want := range map[string]number{`12`: 12, `"12"`: 12} {
		var got number
		if err := json.Unmarshal([]byte(document), &got); err != nil || got != want {
			t.Errorf("%s: got %d, %v", document, got, err)
		}
	}
	var got number
	if err := json.Unmarshal([]byte(`"twelve"`), &got); err == nil {
		t.Errorf("a word is the number %d", got)
	}
}

func TestFailedToWriteMetadata(t *testing.T) {
	const traceback = "Error EINVAL: Traceback (most recent call last):\n"
	for name, c := range map[string]struct {
		stderr string
		want   bool
	}{
		"corrected version, fsync": {"Error ENOSPC: fsync failed", true},
		"corrected version, write": {"Error ENOSPC: error in write", true},
		"affected version, fsync":  {traceback + "  File \"metadata_manager.py\", line 105, in flush\ncephfs.NoSpace: fsync failed: No space left on device [Errno 28]", true},
		"affected version, write":  {traceback + "  File \"/usr/share/ceph/mgr/volumes/fs/operations/versions/metadata_manager.py\", line 104, in flush\ncephfs.NoSpace: error in write: No space left on device [Errno 28]", true},
		"no permission":            {"Error EACCES: Permission denied", false},
		"no space for what":        {"Error ENOSPC: No space left on device", false},
		"no space elsewhere":       {traceback + "cephfs.NoSpace: fsync failed", false},
		"no space in another traceback": {traceback + "  File \"metadata_manager.py\", line 104, in flush\nSomeError\n" +
			"Traceback (most recent call last):\ncephfs.NoSpace: fsync failed: No space left on device [Errno 28]", false},
		"another invalid argument": {"Error EINVAL: missing command argument", false},
		"nothing":                  {"", false},
	} {
		if got := failedToWriteMetadata(c.stderr); got != c.want {
			t.Errorf("%s: got %t", name, got)
		}
	}
}
