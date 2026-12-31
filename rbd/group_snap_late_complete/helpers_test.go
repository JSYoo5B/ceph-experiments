package group_snap_late_complete

import (
	"maps"
	"testing"
)

func TestDecodeRecord(t *testing.T) {
	const value = "\x01\x01\x0f\x00\x00\x00" + "\x02\x00\x00\x00id" + "\x04\x00\x00\x00name" + "\x01" + "members"
	id, name, complete, err := decodeRecord(value)
	if id != "id" || name != "name" || !complete || err != nil {
		t.Errorf("got %q, %q, %t, %v", id, name, complete, err)
	}
	if _, _, complete, err := decodeRecord(value[:20] + "\x00"); complete || err != nil {
		t.Errorf("incomplete record: got %t, %v", complete, err)
	}
	for _, end := range []int{0, 5, 8, 11, 14, 18, 20} {
		if _, _, _, err := decodeRecord(value[:end]); err == nil {
			t.Errorf("accepted the first %d bytes", end)
		}
	}
}

func TestGroupState(t *testing.T) {
	state := func() groupState {
		return groupState{Header: map[string]string{"snapshot_h": "record", "snap_order_h": "1", "snap_seq": "2"}, Listed: []string{"healthy"}, OnImage: []string{"healthy"}}
	}
	if s := state(); checkSnapshots(s, "healthy") != nil || !s.equal(state()) {
		t.Errorf("refused %+v", s)
	}
	for name, change := range map[string]func(*groupState){
		"a record is left":           func(s *groupState) { s.Header["snapshot_v"] = "record" },
		"an order entry is left":     func(s *groupState) { s.Header["snap_order_v"] = "2" },
		"an order entry is missing":  func(s *groupState) { delete(s.Header, "snap_order_h") },
		"another snapshot is listed": func(s *groupState) { s.Listed = append(s.Listed, "victim") },
		"the list fails":             func(s *groupState) { s.Listed, s.ListError = nil, einval },
		"the image has another":      func(s *groupState) { s.OnImage = append(s.OnImage, "victim") },
	} {
		s := state()
		change(&s)
		if checkSnapshots(s, "healthy") == nil || s.equal(state()) {
			t.Errorf("%s: accepted %+v", name, s)
		}
	}
	s := state()
	with := s.headerWith(record{"snapshot_v", "record"})
	if want := (map[string]string{"snapshot_h": "record", "snap_order_h": "1", "snap_seq": "2", "snapshot_v": "record"}); !maps.Equal(with, want) || !s.equal(state()) {
		t.Errorf("got %v and changed %v", with, s)
	}
}
