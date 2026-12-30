package fs_down_with_ephemeral_pins_aborts_mds_test

import (
	"encoding/json"
	"testing"
)

const assertion = "mds_rank_t MDCache::hash_into_rank_bucket(inodeno_t, frag_t): result >= 0 && result < max_mds"

func TestFailedAssertion(t *testing.T) {
	log := "/src/mds/MDCache.cc: In function 'mds_rank_t MDCache::hash_into_rank_bucket(inodeno_t, frag_t)' thread ffff time 1\n/src/mds/MDCache.cc: 910: FAILED ceph_assert(result >= 0 && result < max_mds)\n"
	if got := failedAssertion(log); got != assertion {
		t.Errorf("got %q", got)
	}
	if got := failedAssertion("started"); got != "" {
		t.Errorf("got %q without an assertion", got)
	}
}

func TestMap(t *testing.T) {
	var m mdsMap
	if err := json.Unmarshal([]byte(`{"in":[0,1],"info":{"gid_1":{"state":"up:active"},"gid_2":{"state":"up:stopping"}}}`), &m); err != nil {
		t.Fatal(err)
	}
	if m.active() != 1 || len(m.In) != 2 {
		t.Errorf("%+v", m)
	}
}

func TestPinned(t *testing.T) {
	var subtrees []subtree
	document := `[{"is_auth":true,"dir":{"path":""}},{"is_auth":true,"dir":{"path":"/tree"}},{"is_auth":false,"dir":{"path":"/tree"}}]`
	if err := json.Unmarshal([]byte(document), &subtrees); err != nil {
		t.Fatal(err)
	}
	if got := pinned(subtrees); got != 1 {
		t.Errorf("got %d", got)
	}
}

func TestJudge(t *testing.T) {
	up, aborted := daemon{Running: true}, daemon{Assertion: assertion}
	for name, c := range map[string]struct {
		state                 state
		reproduced, wantError bool
	}{
		"one aborted":               {state{[]int{0}, []daemon{aborted, up, up}}, true, false},
		"all aborted":               {state{[]int{0, 1}, []daemon{aborted, aborted, aborted}}, true, false},
		"it went down":              {state{nil, []daemon{up, up, up}}, false, false},
		"it hangs":                  {state{[]int{0}, []daemon{up, up, up}}, false, true},
		"another assertion":         {state{[]int{0}, []daemon{{Assertion: "void f(): x"}, up, up}}, false, true},
		"one ended without a cause": {state{[]int{0}, []daemon{{}, up, up}}, false, true},
		"aborted, but down":         {state{nil, []daemon{aborted, up, up}}, false, true},
	} {
		symptoms, err := judge(c.state)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
