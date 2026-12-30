package fs_down_with_ephemeral_pins_aborts_mds_test

import (
	"fmt"
	"strings"
)

// mdsMap is the part of "ceph fs get" about the ranks.
type mdsMap struct {
	// In has the ranks that did not stop, whether an MDS holds them or not.
	In   []int `json:"in"`
	Info map[string]struct {
		State string `json:"state"`
	} `json:"info"`
}

func (m mdsMap) active() int {
	n := 0
	for _, mds := range m.Info {
		if mds.State == "up:active" {
			n++
		}
	}
	return n
}

// subtree is an entry of "get subtrees" of an MDS.
type subtree struct {
	Auth bool `json:"is_auth"`
	Dir  struct {
		Path string `json:"path"`
	} `json:"dir"`
}

// pinned returns how many fragments of the directory /tree the MDS is responsible
// for. A distributed pin splits the directory and gives its fragments to the ranks,
// each as a subtree of its own.
func pinned(subtrees []subtree) int {
	n := 0
	for _, s := range subtrees {
		if s.Auth && s.Dir.Path == "/tree" {
			n++
		}
	}
	return n
}

// daemon is what an MDS showed.
type daemon struct {
	Running bool
	// Assertion is the first failed assertion in the log, if it has one.
	Assertion string
}

// state is the filesystem after it was taken down.
type state struct {
	Ranks   []int
	Daemons []daemon
}

// ended reports whether an MDS ended or has a failed assertion.
func (s state) ended() bool {
	for _, d := range s.Daemons {
		if !d.Running || d.Assertion != "" {
			return true
		}
	}
	return false
}

// down reports whether all ranks stopped while the MDSs run.
func (s state) down() bool { return len(s.Ranks) == 0 && !s.ended() }

// failedAssertion returns the function and the condition of the first failed
// assertion in the log of a daemon. It is empty without one.
func failedAssertion(log string) string {
	lines := strings.Split(log, "\n")
	for i, line := range lines {
		if _, condition, found := strings.Cut(line, "FAILED ceph_assert("); found {
			function := ""
			if i > 0 {
				_, function, _ = strings.Cut(lines[i-1], "In function '")
				function, _, _ = strings.Cut(function, "'")
			}
			return function + ": " + strings.TrimSuffix(strings.TrimSpace(condition), ")")
		}
	}
	return ""
}

// judge returns the symptom that an MDS aborted on the rank of a pin and the
// filesystem is not down. Without it all ranks must have stopped.
func judge(s state) ([]string, error) {
	aborted := 0
	for _, d := range s.Daemons {
		switch {
		case d.Running && d.Assertion == "":
		case !d.Running && strings.Contains(d.Assertion, "hash_into_rank_bucket") && strings.HasSuffix(d.Assertion, "result >= 0 && result < max_mds"):
			aborted++
		default:
			return nil, fmt.Errorf("an MDS failed in another way: %+v", s)
		}
	}
	switch {
	case aborted > 0 && len(s.Ranks) > 0:
		return []string{"an MDS aborted and the filesystem did not go down"}, nil
	case !s.down():
		return nil, fmt.Errorf("the filesystem neither went down nor aborted an MDS: %+v", s)
	}
	return nil, nil
}
