package cephfs_dangling_symlink_create_test

import (
	"slices"
	"strings"
	"syscall"
	"testing"
)

func validLiveState() liveState {
	return liveState{
		Entries:     []string{"alias", "source", "target"},
		Link:        []uint64{1, syscall.S_IFLNK, 0, 0, 1},
		Source:      []uint64{2, syscall.S_IFREG, 0, 0, 1},
		Target:      []uint64{3, syscall.S_IFREG, 0, 0, 1},
		Resolved:    []uint64{3, syscall.S_IFREG, 0, 0, 1},
		Destination: "target", Content: "original", SourceContent: "input",
	}
}

// Like createReports, build independent synthetic observations so changing
// one report cannot also change the baseline or another call's evidence.
func validLiveControl() liveControl {
	c := liveControl{Before: validLiveState()}
	for _, op := range []string{"mkdir", "link", "mknod", "symlink"} {
		c.Calls = append(c.Calls, collision{op, int(syscall.EEXIST), validLiveState()})
	}
	return c
}

func requireRejected(t *testing.T, c liveControl, prefix string) {
	t.Helper()
	if err := checkLiveControl(c); err == nil || !strings.HasPrefix(err.Error(), prefix) {
		t.Fatalf("got %v, want error starting with %q", err, prefix)
	}
}

func TestLiveControl(t *testing.T) {
	if err := checkLiveControl(validLiveControl()); err != nil {
		t.Fatal(err)
	}
	calls := validLiveControl().Calls
	for i, call := range calls {
		t.Run(call.Operation, func(t *testing.T) {
			t.Run("missing call", func(t *testing.T) {
				c := validLiveControl()
				c.Calls = slices.Delete(c.Calls, i, i+1)
				requireRejected(t, c, "got 3 calls, want 4")
			})
			t.Run("extra report", func(t *testing.T) {
				c := validLiveControl()
				c.Calls = append(c.Calls, c.Calls[i])
				requireRejected(t, c, "got 5 calls, want 4")
			})
			for name, change := range map[string]func(*collision){
				"duplicate instead of expected call": func(r *collision) { *r = calls[(i+1)%len(calls)] },
				"reports of another case":            func(r *collision) { r.Operation = "unknown" },
				"live symlink not reported":          func(r *collision) { r.Errno = 0 },
				"another errno":                      func(r *collision) { r.Errno = int(syscall.ENOENT) },
				"control failure":                    func(r *collision) { r.Errno = int(syscall.EIO) },
			} {
				t.Run(name, func(t *testing.T) {
					c := validLiveControl()
					change(&c.Calls[i])
					requireRejected(t, c, "want "+call.Operation+" EEXIST")
				})
			}
			for name, change := range map[string]func(*liveState){
				"missing state":                  func(s *liveState) { *s = liveState{} },
				"missing resolution":             func(s *liveState) { s.Resolved = nil },
				"live symlink's file gone":       func(s *liveState) { s.Target = nil },
				"symlink missing":                func(s *liveState) { s.Link = nil },
				"the symlink replaced":           func(s *liveState) { s.Link[0]++ },
				"symlink with another target":    func(s *liveState) { s.Destination = "source" },
				"changed link count":             func(s *liveState) { s.Source[4]++ },
				"changed target":                 func(s *liveState) { s.Content = "edited" },
				"changed directory":              func(s *liveState) { s.Entries = s.Entries[1:] },
				"another name beside the target": func(s *liveState) { s.Entries = append(s.Entries, "other") },
				"regular file replaced":          func(s *liveState) { s.Target[1] = syscall.S_IFDIR },
			} {
				t.Run(name, func(t *testing.T) {
					c := validLiveControl()
					change(&c.Calls[i].After)
					requireRejected(t, c, call.Operation+" changed state or lost an observation")
				})
			}
		})
	}
}

func TestLiveControlRejectsInvalidBaseline(t *testing.T) {
	// Agreement across reports cannot establish a missing or invalid control.
	for _, tc := range []struct {
		name   string
		change func(*liveState)
		want   string
	}{
		{"missing baseline", func(s *liveState) { *s = liveState{} }, "unexpected initial directory"},
		{"missing metadata", func(s *liveState) { s.Target, s.Resolved = nil, nil }, "invalid target metadata"},
		{"source is not a file", func(s *liveState) { s.Source[1] = syscall.S_IFDIR }, "invalid source metadata"},
		{"missing link", func(s *liveState) { s.Link = nil }, "invalid alias metadata"},
		{"wrong link text", func(s *liveState) { s.Destination = "source" }, "unexpected initial directory"},
		{"wrong resolved inode", func(s *liveState) { s.Resolved[0]++ }, "unexpected inode identities"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := validLiveControl()
			tc.change(&c.Before)
			for i := range c.Calls {
				tc.change(&c.Calls[i].After)
			}
			requireRejected(t, c, tc.want)
		})
	}
}
