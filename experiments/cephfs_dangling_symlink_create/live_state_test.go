package cephfs_dangling_symlink_create_test

import (
	"syscall"
	"testing"
)

func validLiveControl() liveControl {
	state := liveState{
		Entries:     []string{"alias", "source", "target"},
		Link:        []uint64{1, syscall.S_IFLNK, 0, 0, 1},
		Source:      []uint64{2, syscall.S_IFREG, 0, 0, 1},
		Target:      []uint64{3, syscall.S_IFREG, 0, 0, 1},
		Resolved:    []uint64{3, syscall.S_IFREG, 0, 0, 1},
		Destination: "target", Content: "original", SourceContent: "input",
	}
	c := liveControl{Before: state}
	for _, op := range []string{"mkdir", "link", "mknod", "symlink"} {
		c.Calls = append(c.Calls, collision{op, int(syscall.EEXIST), state})
	}
	return c
}

func TestLiveControl(t *testing.T) {
	if err := checkLiveControl(validLiveControl()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*liveControl){
		"missing baseline":   func(c *liveControl) { c.Before = liveState{} },
		"missing call":       func(c *liveControl) { c.Calls = c.Calls[:3] },
		"duplicate call":     func(c *liveControl) { c.Calls[1] = c.Calls[0] },
		"success":            func(c *liveControl) { c.Calls[0].Errno = 0 },
		"other error":        func(c *liveControl) { c.Calls[1].Errno = int(syscall.EIO) },
		"missing state":      func(c *liveControl) { c.Calls[2].After = liveState{} },
		"missing resolution": func(c *liveControl) { c.Calls[3].After.Resolved = nil },
		"replaced link":      func(c *liveControl) { c.Calls[0].After.Link = []uint64{4, syscall.S_IFLNK, 0, 0, 1} },
		"retargeted link":    func(c *liveControl) { c.Calls[1].After.Destination = "source" },
		"changed link count": func(c *liveControl) { c.Calls[1].After.Source = []uint64{2, syscall.S_IFREG, 0, 0, 2} },
		"changed target":     func(c *liveControl) { c.Calls[2].After.Content = "edited" },
		"changed directory":  func(c *liveControl) { c.Calls[3].After.Entries = []string{"source", "target"} },
		"consistently missing metadata": func(c *liveControl) {
			c.Before.Target = nil
			c.Before.Resolved = nil
			for i := range c.Calls {
				c.Calls[i].After = c.Before
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := validLiveControl()
			change(&c)
			if checkLiveControl(c) == nil {
				t.Fatal("accepted invalid control")
			}
		})
	}
}
