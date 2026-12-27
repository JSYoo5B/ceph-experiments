package cephfs_authorization_isolation_test

import "testing"

func TestJudge(t *testing.T) {
	before := observation{Root: "EPERM", Sibling: "EPERM", Live: payload, Snapshot: payload, Size: len(payload)}
	intact := before
	intact.Deleted = true
	intact.Live = "ENOENT"
	denied := intact
	denied.Snapshot, denied.StatError, denied.Size = "EACCES", "EACCES", 0
	for _, tc := range []struct {
		name  string
		after observation
		want  int
	}{
		{"intact", intact, 0}, {"denied", denied, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			symptoms, err := judge(before, tc.after)
			if err != nil || len(symptoms) != tc.want {
				t.Fatalf("got %v, %v", symptoms, err)
			}
		})
	}
	for name, change := range map[string]func(*observation, *observation){
		"root mounted":          func(b, a *observation) { b.Root = "ok" },
		"sibling unchecked":     func(b, a *observation) { a.Sibling = "" },
		"missing live baseline": func(b, a *observation) { b.Live = "ENOENT" },
		"wrong snapshot":        func(b, a *observation) { b.Snapshot = "other" },
		"wrong size":            func(b, a *observation) { b.Size++ },
		"no deletion":           func(b, a *observation) { a.Deleted = false },
		"live still present":    func(b, a *observation) { a.Live = payload },
		"unexpected error":      func(b, a *observation) { a.Snapshot = "EIO" },
		"missing stat":          func(b, a *observation) { a.StatError = "" },
		"only stat denied":      func(b, a *observation) { a.Snapshot = payload },
		"changed bytes":         func(b, a *observation) { *a = intact; a.Snapshot = "other" },
		"changed size":          func(b, a *observation) { *a = intact; a.Size++ },
	} {
		t.Run(name, func(t *testing.T) {
			b, a := before, denied
			change(&b, &a)
			if _, err := judge(b, a); err == nil {
				t.Fatal("accepted invalid observation")
			}
		})
	}
}
