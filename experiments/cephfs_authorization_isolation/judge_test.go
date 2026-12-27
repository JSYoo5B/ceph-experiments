package cephfs_authorization_isolation_test

import "testing"

func TestJudgeSnapshot(t *testing.T) {
	before := snapshotObservation{Root: "EPERM", Sibling: "EPERM", Live: payload, Snapshot: payload, Size: len(payload)}
	intact := before
	intact.Deleted = true
	intact.Live = "ENOENT"
	denied := intact
	denied.Snapshot, denied.StatError, denied.Size = "EACCES", "EACCES", 0
	for _, tc := range []struct {
		name  string
		after snapshotObservation
		want  int
	}{
		{"intact", intact, 0}, {"denied", denied, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			symptoms, err := judgeSnapshot(before, tc.after)
			if err != nil || len(symptoms) != tc.want {
				t.Fatalf("got %v, %v", symptoms, err)
			}
		})
	}
	for name, change := range map[string]func(*snapshotObservation, *snapshotObservation){
		"root mounted":          func(b, a *snapshotObservation) { b.Root = "ok" },
		"sibling unchecked":     func(b, a *snapshotObservation) { a.Sibling = "" },
		"missing live baseline": func(b, a *snapshotObservation) { b.Live = "ENOENT" },
		"wrong snapshot":        func(b, a *snapshotObservation) { b.Snapshot = "other" },
		"wrong size":            func(b, a *snapshotObservation) { b.Size++ },
		"no deletion":           func(b, a *snapshotObservation) { a.Deleted = false },
		"live still present":    func(b, a *snapshotObservation) { a.Live = payload },
		"unexpected error":      func(b, a *snapshotObservation) { a.Snapshot = "EIO" },
		"missing stat":          func(b, a *snapshotObservation) { a.StatError = "" },
		"only stat denied":      func(b, a *snapshotObservation) { a.Snapshot = payload },
		"changed bytes":         func(b, a *snapshotObservation) { *a = intact; a.Snapshot = "other" },
		"changed size":          func(b, a *snapshotObservation) { *a = intact; a.Size++ },
	} {
		t.Run(name, func(t *testing.T) {
			b, a := before, denied
			change(&b, &a)
			if _, err := judgeSnapshot(b, a); err == nil {
				t.Fatal("accepted invalid observation")
			}
		})
	}
}

func TestJudgeCaps(t *testing.T) {
	full := func(fs string) capsAccess {
		return capsAccess{Mount: "ok", Read: "seed-of-" + fs, Create: "ok", Mkdir: "ok"}
	}
	// observe returns valid observations in which writes to the read-only
	// filesystem gave result.
	observe := func(result string) []capsObservation {
		var observed []capsObservation
		for _, v := range capsVariants() {
			readOnly := capsAccess{Mount: "ok", Read: "seed-of-" + v.readOnly, Create: result, Mkdir: result}
			observed = append(observed, capsObservation{v, readOnly, full(v.writable)})
		}
		return observed
	}
	refused := capsAccess{Mount: "EPERM"}
	mkdirOnly := observe("EACCES")
	mkdirOnly[2].onReadOnly.Mkdir = "ok"
	for _, tc := range []struct {
		name     string
		observed []capsObservation
		want     int
	}{
		{"isolated", observe("EACCES"), 0}, {"granted", observe("ok"), 8}, {"one mkdir granted", mkdirOnly, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			symptoms, err := judgeCaps(tc.observed, full(CephFSIsolationFSA), refused)
			if err != nil || len(symptoms) != tc.want {
				t.Fatalf("got %v, %v", symptoms, err)
			}
		})
	}
	for name, change := range map[string]func(o []capsObservation, own, foreign *capsAccess) []capsObservation{
		"missing variant": func(o []capsObservation, _, _ *capsAccess) []capsObservation { return o[1:] },
		"writable create refused": func(o []capsObservation, _, _ *capsAccess) []capsObservation {
			o[0].onWritable.Create = "EACCES"
			return o
		},
		"read-only mount refused": func(o []capsObservation, _, _ *capsAccess) []capsObservation {
			o[1].onReadOnly.Mount = "EPERM"
			return o
		},
		"read-only seed unreadable": func(o []capsObservation, _, _ *capsAccess) []capsObservation {
			o[2].onReadOnly.Read = "EACCES"
			return o
		},
		"unexpected error": func(o []capsObservation, _, _ *capsAccess) []capsObservation {
			o[3].onReadOnly.Create = "EIO"
			return o
		},
		"mkdir unchecked":        func(o []capsObservation, _, _ *capsAccess) []capsObservation { o[3].onReadOnly.Mkdir = ""; return o },
		"own filesystem refused": func(o []capsObservation, own, _ *capsAccess) []capsObservation { own.Create = "EACCES"; return o },
		"foreign mounted":        func(o []capsObservation, _, foreign *capsAccess) []capsObservation { foreign.Mount = "ok"; return o },
	} {
		t.Run(name, func(t *testing.T) {
			own, foreign := full(CephFSIsolationFSA), refused
			if _, err := judgeCaps(change(observe("ok"), &own, &foreign), own, foreign); err == nil {
				t.Fatal("accepted invalid observation")
			}
		})
	}
}

func TestJudgeSubvolumes(t *testing.T) {
	// observe returns the two subvolumes in the given namespaces. When they
	// differ, each reader is refused the object of the other.
	observe := func(namespaceA, namespaceB string) []tenantObservation {
		tenant := func(group, other, namespace string) tenantObservation {
			o := tenantObservation{Group: group, Pool: "data", Namespace: namespace,
				OSDCaps: "allow r pool=data namespace=" + namespace,
				OwnFile: tenantBytes(group), OwnObject: tenantBytes(group), OtherObject: "EPERM"}
			if namespaceA == namespaceB {
				o.OtherObject = tenantBytes(other)
			}
			return o
		}
		return []tenantObservation{tenant("a", "b", namespaceA), tenant("b", "a", namespaceB)}
	}
	wideCaps := observe("ns", "ns-b")
	wideCaps[0].OSDCaps += ", allow r pool=data namespace=ns-b"
	for _, tc := range []struct {
		name     string
		observed []tenantObservation
		want     int
	}{
		{"isolated", observe("ns-a", "ns-b"), 0}, {"namespace prefix", observe("ns", "ns-b"), 0},
		{"shared", observe("ns", "ns"), 3}, {"caps for both", wideCaps, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			symptoms, err := judgeSubvolumes(tc.observed)
			if err != nil || len(symptoms) != tc.want {
				t.Fatalf("got %v, %v", symptoms, err)
			}
		})
	}
	for name, change := range map[string]func([]tenantObservation){
		"no namespace":          func(o []tenantObservation) { o[0].Namespace = "" },
		"different pools":       func(o []tenantObservation) { o[1].Pool = "other" },
		"caps without own":      func(o []tenantObservation) { o[0].OSDCaps = "allow r pool=data" },
		"own file unreadable":   func(o []tenantObservation) { o[1].OwnFile = "EACCES" },
		"own object unreadable": func(o []tenantObservation) { o[1].OwnObject = "EPERM" },
		"other object missing":  func(o []tenantObservation) { o[0].OtherObject = "ENOENT" },
		"other object unread":   func(o []tenantObservation) { o[0].OtherObject = "" },
	} {
		t.Run(name, func(t *testing.T) {
			o := observe("ns", "ns")
			change(o)
			if _, err := judgeSubvolumes(o); err == nil {
				t.Fatal("accepted invalid observation")
			}
		})
	}
	if _, err := judgeSubvolumes(observe("ns", "ns")[:1]); err == nil {
		t.Fatal("accepted a single subvolume")
	}
}
