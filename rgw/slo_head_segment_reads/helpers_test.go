package slo_head_segment_reads

import (
	"reflect"
	"strings"
	"testing"
)

// The descriptions below have the form the OSD prints for a client
// operation. They are synthetic inputs of the readers, not native evidence
// of what a gateway sends.
const (
	opManifest = `osd_op(client.4567.0:10 7.3 7:c1a2b3d4:::m.1_slo:head [call version.read in=11b,getxattrs,stat] snapc 0=[] ondisk+read+known_if_redirected e45)`
	opSegment  = `osd_op(client.4567.0:11 7.1 7:81a2b3d4:::s.2_segment-0000:head [call version.read in=11b,getxattrs,stat,read 0~3145728] snapc 0=[] ondisk+read+known_if_redirected e45)`
	opMarker   = `osd_op(client.9000.0:1 7.0 7:01a2b3d4:::tc-slo-window-1:head [create] snapc 0=[] ondisk+write+known_if_redirected e45)`
	opIndex    = `osd_op(client.4567.0:12 6.2 6:41a2b3d4:::.dir.s.2.0:head [call rgw.bucket_list in=40b] snapc 0=[] ondisk+read+known_if_redirected e45)`
)

func historyReport(size string, descriptions ...string) []byte {
	entries := make([]string, len(descriptions))
	for i, description := range descriptions {
		entries[i] = `{"description":"` + description + `","initiated_at":"2026-01-01T00:00:00.000000+0000"}`
	}
	return []byte(`{"size":` + size + `,"duration":3600,"ops":[` + strings.Join(entries, ",") + `]}`)
}

func TestParseOpHistoryReadsClientOperations(t *testing.T) {
	got, err := parseOpHistory(historyReport("20000", opManifest, "osd_repop(client.1.0:2 7.3 e45/40)", opSegment))
	if err != nil {
		t.Fatal(err)
	}
	want := opHistory{Size: 20000, Total: 3, Ops: []osdOp{
		{ReqID: "client.4567.0:10", Pool: 7, Object: "m.1_slo", Subs: []string{"call version.read in=11b", "getxattrs", "stat"}},
		{ReqID: "client.4567.0:11", Pool: 7, Object: "s.2_segment-0000", Subs: []string{"call version.read in=11b", "getxattrs", "stat", "read 0~3145728"}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("history = %+v, want %+v", got, want)
	}
	// An empty history is an observation.
	if got, err := parseOpHistory([]byte(`{"size":20,"duration":600,"ops":[]}`)); err != nil || got.Total != 0 || got.Size != 20 {
		t.Fatalf("empty history = %+v, %v", got, err)
	}
}

func TestParseOpHistoryRefusesWhatItCannotRead(t *testing.T) {
	for name, report := range map[string]string{
		"not JSON":                 `osd.0 is not running`,
		"no size":                  `{"duration":600,"ops":[]}`,
		"null size":                `{"size":null,"ops":[]}`,
		"no op list":               `{"size":20}`,
		"null op list":             `{"size":20,"ops":null}`,
		"entry without a text":     `{"size":20,"ops":[{"initiated_at":"x"}]}`,
		"entry with a null text":   `{"size":20,"ops":[{"description":null}]}`,
		"operation without a PG":   string(historyReport("20", "osd_op(client.4567.0:10)")),
		"operation without a pool": string(historyReport("20", "osd_op(client.4567.0:10 x.3 7:c1a2b3d4:::m:head [stat] snapc 0=[] e45)")),
		"operation without a text": string(historyReport("20", "osd_op()")),
		"operation that ends late": string(historyReport("20", "osd_op(client.4567.0:10 7.3 7:c1a2b3d4:::m:head [stat] snapc 0=[] e45")),
	} {
		if got, err := parseOpHistory([]byte(report)); err == nil {
			t.Errorf("%s: read as %+v", name, got)
		}
	}
}

// An operation on a PG has no object, and an operation whose object or
// sub-operations have another form is kept as unread with its pool.
func TestParseOSDOpKeepsWhatItCannotRead(t *testing.T) {
	listing, err := parseOSDOp("osd_op(client.4150.0:4 2.0 2:00000000::::head [pgnls start_epoch 9] snapc 0=[] ondisk+read+ignore_overlay e9)")
	if want := (osdOp{ReqID: "client.4150.0:4", Pool: 2, Subs: []string{"pgnls start_epoch 9"}}); err != nil || !reflect.DeepEqual(listing, want) {
		t.Fatalf("PG operation = %+v, %v, want %+v", listing, err, want)
	}
	for name, description := range map[string]string{
		"undecoded operation":    "osd_op(client.4567.0:10 7.3 7.c1a2b3d4 (undecoded) ondisk+read e45)",
		"no sub-operations":      "osd_op(client.4567.0:10 7.3 7:c1a2b3d4:::m.1_slo:head snapc 0=[] ondisk+read e45)",
		"unended sub-operations": "osd_op(client.4567.0:10 7.3 7:c1a2b3d4:::m.1_slo:head [stat ondisk+read e45)",
		"object of another pool": "osd_op(client.4567.0:10 7.3 8:c1a2b3d4:::m.1_slo:head [stat] snapc 0=[] ondisk+read e45)",
		"object in another form": "osd_op(client.4567.0:10 7.3 MIN [stat] snapc 0=[] ondisk+read e45)",
		"empty sub-operation":    "osd_op(client.4567.0:10 7.3 7:c1a2b3d4:::m:head [stat,] snapc 0=[] e45)",
	} {
		got, err := parseOSDOp(description)
		if err != nil || got.ReqID != "client.4567.0:10" || got.Pool != 7 || got.Unread == "" || got.Object != "" || got.Subs != nil {
			t.Errorf("%s: read as %+v, %v, want an unread operation of pool 7", name, got, err)
		}
	}
}

func TestParseSubClassifiesReads(t *testing.T) {
	for sub, want := range map[string]extent{
		"read 0~3145728":       {Off: 0, Len: 3145728},
		"read 0~4194304":       {Off: 0, Len: 4194304},
		"read 4194304~1048576": {Off: 4194304, Len: 1048576},
		// A length of zero is kept: it asks for the rest of the object.
		"read 0~0":       {Off: 0, Len: 0},
		"read 1048576~0": {Off: 1048576, Len: 0},
	} {
		if got, other := parseSub(sub); other || got == nil || *got != want {
			t.Errorf("%q = %v, other %t, want %v", sub, got, other, want)
		}
	}
	for _, sub := range []string{"call version.read in=11b", "call version.read", "getxattrs", "stat"} {
		if got, other := parseSub(sub); other || got != nil {
			t.Errorf("%q = %v, other %t, want a metadata sub-operation", sub, got, other)
		}
	}
	// Everything else is unclassified: a call of another method, of a
	// method the history does not name, or with anything but the size of
	// its input after it; a metadata verb with anything after it; a read
	// in another form or with anything after its extent; other data
	// operations and writes.
	for _, sub := range []string{
		"", "call", "call in=11b", "call rgw.obj_store_pg_ver in=20b", "call version.read_all in=11b", "call version.read out=48b",
		"call version.read in=11b out=48b", "call version.read in=x", "call version.set in=30b", "call refcount.read in=2b",
		"getxattr user.rgw.acl", "getxattrs in=4b", "stat out=16b", "statfs", "getxattrsx",
		"read", "read 0", "read x~1", "read 0~y", "read -1~4", "read 0~-4", "read 0~4 retry", "read 0~4096 [1@0]",
		"read 0~4096 [fadvise_sequential]", "read 0~3145728 out=3145728b", "read 0~4096 in=0b", "readx 0~4",
		"sparse-read 0~4096", "sync_read 0~4096", "mapext 0~4096", "cmpext 0~4096", "checksum", "writefull 0~4096", "create", "setxattr user.rgw.acl (10)",
	} {
		if got, other := parseSub(sub); !other || got != nil {
			t.Errorf("%q = %v, other %t, want an unclassified sub-operation", sub, got, other)
		}
	}
}

func TestObjectOpsCovers(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reads []extent
		size  int64
		want  bool
	}{
		{"one read of the object", []extent{{0, 100}}, 100, true},
		{"a read beyond the end", []extent{{0, 4096}}, 100, true},
		{"adjacent reads in any order", []extent{{50, 50}, {0, 50}}, 100, true},
		{"overlapping reads", []extent{{0, 60}, {40, 60}}, 100, true},
		// A length of zero reads from the offset to the end of the object.
		{"a read of the rest from the start", []extent{{0, 0}}, 100, true},
		{"a read of the rest from the middle", []extent{{40, 0}}, 100, false},
		{"the first bytes and a read of the rest", []extent{{0, 40}, {40, 0}}, 100, true},
		{"the first bytes and a read of the rest after a hole", []extent{{0, 40}, {41, 0}}, 100, false},
		{"a read of the rest from the end", []extent{{100, 0}}, 100, false},
		{"a read of the rest from beyond the end", []extent{{4096, 0}}, 100, false},
		{"no read", nil, 100, false},
		{"a read of the first bytes", []extent{{0, 99}}, 100, false},
		{"a read that starts late", []extent{{1, 99}}, 100, false},
		{"a hole between reads", []extent{{0, 40}, {60, 40}}, 100, false},
		{"a read that starts beyond the end", []extent{{100, 50}}, 100, false},
		{"an object without a size", []extent{{0, 100}}, 0, false},
	} {
		ops := objectOps{Reads: tc.reads}
		if got := ops.covers(tc.size); got != tc.want {
			t.Errorf("%s: covers = %t, want %t", tc.name, got, tc.want)
		}
	}
}

func TestReadOutDeltaRefusesACounterThatWentDown(t *testing.T) {
	for _, tc := range []struct{ before, after, want int64 }{{0, 0, 0}, {900, 900, 0}, {900, 9441231, 9440331}} {
		if got, err := readOutDelta(tc.before, tc.after); err != nil || got != tc.want {
			t.Errorf("from %d to %d = %d, %v, want %d", tc.before, tc.after, got, err, tc.want)
		}
	}
	for _, tc := range []struct{ before, after int64 }{{9441231, 900}, {1, 0}, {-1, 5}, {0, -1}} {
		if got, err := readOutDelta(tc.before, tc.after); err == nil {
			t.Errorf("from %d to %d read as %d", tc.before, tc.after, got)
		}
	}
}

func TestWindowOpsReturnsTheNewOperationsOfTheDataPool(t *testing.T) {
	seen := map[string]int{"client.4567.0:10": 1}
	history, err := parseOpHistory(historyReport("20000", opManifest, opSegment, opIndex, opMarker))
	if err != nil {
		t.Fatal(err)
	}
	got, err := windowOps(history, seen, 7, "tc-slo-window-1")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]objectOps{"s.2_segment-0000": {Requests: 1, Reads: []extent{{0, 3145728}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("window = %+v, want %+v", got, want)
	}
	// The same history has nothing new, and so no marker of a window.
	if got, err := windowOps(history, seen, 7, "tc-slo-window-1"); err == nil {
		t.Fatalf("a history without a new marker was read as the window %+v", got)
	}
	// An unread operation of another pool does not concern the window, and
	// an operation on a PG of the data pool is kept without an object name.
	held := []string{opManifest, opSegment, opIndex, opMarker,
		"osd_op(client.4567.0:20 6.3 6.c1a2b3d4 (undecoded) ondisk+read e45)",
		"osd_op(client.4567.0:21 7.0 7:00000000::::head [pgnls start_epoch 9] snapc 0=[] ondisk+read e45)",
		strings.ReplaceAll(strings.ReplaceAll(opMarker, "window-1", "window-9"), "client.9000.0:1", "client.9009.0:1")}
	history, err = parseOpHistory(historyReport("20000", held...))
	if err != nil {
		t.Fatal(err)
	}
	got, err = windowOps(history, seen, 7, "tc-slo-window-9")
	if want := (map[string]objectOps{"": {Requests: 1, Other: []string{"pgnls start_epoch 9"}}}); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("window = %+v, %v, want %+v", got, err, want)
	}
	// A sub-operation that is neither a read nor a known metadata read is
	// kept: a write, and a call of a method the case does not know.
	held = append(held,
		`osd_op(client.4567.0:13 7.3 7:c1a2b3d4:::m.1_slo:head [writefull 0~10,setxattr user.rgw.acl (10)] snapc 0=[] ondisk+write e45)`,
		`osd_op(client.4567.0:14 7.1 7:81a2b3d4:::s.2_segment-0000:head [call refcount.read in=2b,getxattrs,stat] snapc 0=[] ondisk+read e45)`,
		`osd_op(client.4567.0:15 7.1 7:81a2b3d4:::s.2_segment-0001:head [call,getxattrs,stat] snapc 0=[] ondisk+read e45)`,
		strings.ReplaceAll(strings.ReplaceAll(opMarker, "window-1", "window-2"), "client.9000.0:1", "client.9001.0:1"))
	history, err = parseOpHistory(historyReport("20000", held...))
	if err != nil {
		t.Fatal(err)
	}
	got, err = windowOps(history, seen, 7, "tc-slo-window-2")
	want = map[string]objectOps{
		"m.1_slo":          {Requests: 1, Other: []string{"writefull 0~10", "setxattr user.rgw.acl (10)"}},
		"s.2_segment-0000": {Requests: 1, Other: []string{"call refcount.read in=2b"}},
		"s.2_segment-0001": {Requests: 1, Other: []string{"call"}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("window = %+v, %v, want %+v", got, err, want)
	}
}

// A history that no longer holds an operation it held before was reset or
// has dropped entries, so a window read from it may lack operations.
func TestWindowOpsRefusesAHistoryThatLostOperations(t *testing.T) {
	seen := map[string]int{}
	history, err := parseOpHistory(historyReport("20000", opManifest, opSegment, opMarker))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := windowOps(history, seen, 7, "tc-slo-window-1"); err != nil {
		t.Fatal(err)
	}
	next := strings.ReplaceAll(strings.ReplaceAll(opMarker, "window-1", "window-2"), "client.9000.0:1", "client.9001.0:1")
	for name, descriptions := range map[string][]string{
		"an emptied history":        {next},
		"a dropped operation":       {opManifest, opMarker, next},
		"another dropped operation": {opSegment, opMarker, next},
	} {
		history, err := parseOpHistory(historyReport("20000", descriptions...))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		copied := map[string]int{}
		for reqid := range seen {
			copied[reqid] = 1
		}
		if got, err := windowOps(history, copied, 7, "tc-slo-window-2"); err == nil || !strings.Contains(err.Error(), "window not observed") {
			t.Errorf("%s: read as the window %+v, %v", name, got, err)
		}
	}
	history, err = parseOpHistory(historyReport("20000", opManifest, opSegment, opMarker, next))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := windowOps(history, seen, 7, "tc-slo-window-2"); err != nil || len(got) != 0 {
		t.Fatalf("a history that kept its operations = %+v, %v", got, err)
	}
}

// An operation that was sent twice before the window hides nothing of it. A third time does.
func TestWindowOpsAcceptsEarlierDuplicates(t *testing.T) {
	seen := map[string]int{"client.4567.0:10": 2}
	history, err := parseOpHistory(historyReport("20000", opManifest, opManifest, opMarker))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := windowOps(history, seen, 7, "tc-slo-window-1"); err != nil || len(got) != 0 {
		t.Fatalf("window = %+v, %v, want none", got, err)
	}
	history, err = parseOpHistory(historyReport("20000", opManifest, opManifest, opManifest, opMarker))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := windowOps(history, map[string]int{"client.4567.0:10": 2}, 7, "tc-slo-window-1"); err == nil {
		t.Fatalf("a third operation was read as the window %+v", got)
	}
}

func TestWindowOpsRefusesAnIncompleteHistory(t *testing.T) {
	for name, tc := range map[string]struct {
		size         string
		descriptions []string
	}{
		"duplicate request ID hides a read": {"20000", []string{opManifest, strings.Replace(opSegment, "4567.0:11", "4567.0:10", 1), opMarker}},
		"no marker":                         {"20000", []string{opManifest, opSegment}},
		"two markers":                       {"20000", []string{opMarker, strings.ReplaceAll(opMarker, "client.9000.0:1", "client.9001.0:1")}},
		"a full history":                    {"3", []string{opManifest, opSegment, opMarker}},
		"marker of another pool": {"20000", []string{opManifest,
			`osd_op(client.9000.0:1 6.0 6:01a2b3d4:::tc-slo-window-1:head [create] snapc 0=[] ondisk+write e45)`}},
		"an unread operation of the data pool": {"20000", []string{opMarker, "osd_op(client.4567.0:14 7.3 7.c1a2b3d4 (undecoded) ondisk+read e45)"}},
	} {
		history, err := parseOpHistory(historyReport(tc.size, tc.descriptions...))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, err := windowOps(history, map[string]int{}, 7, "tc-slo-window-1"); err == nil {
			t.Errorf("%s: read as the window %+v", name, got)
		}
	}
}

func TestCheckKnown(t *testing.T) {
	head := objectOps{Requests: 1}
	segments := []segment{{"b.2_segment-0000", 100}, {"b.2_segment-0001", 100}}
	for name, tc := range map[string]struct {
		ops  map[string]objectOps
		want string
	}{
		"only the head":                  {map[string]objectOps{"b.1_slo": head}, ""},
		"the head and a segment":         {map[string]objectOps{"b.1_slo": head, "b.2_segment-0001": {Requests: 1, Reads: []extent{{0, 100}}}}, ""},
		"no operation at all":            {nil, "condition not established"},
		"no operation on the head":       {map[string]objectOps{"b.2_segment-0000": head}, "condition not established"},
		"an object of another bucket":    {map[string]objectOps{"b.1_slo": head, "x.9_other": head}, "window not observed"},
		"an object the head's name ends": {map[string]objectOps{"b.1_slo": head, "b.1_slo2": head}, "window not observed"},
		"a tail object of the head":      {map[string]objectOps{"b.1_slo": head, "b.1__shadow_slo_1": head}, "window not observed"},
		"an operation on a PG":           {map[string]objectOps{"b.1_slo": head, "": {Requests: 1, Other: []string{"pgnls start_epoch 9"}}}, "window not observed"},
		"an unclassified read":           {map[string]objectOps{"b.1_slo": {Requests: 1, Other: []string{"sparse-read 0~4096"}}}, "window not observed"},
		"a call of an unknown method":    {map[string]objectOps{"b.1_slo": head, "b.2_segment-0000": {Requests: 1, Other: []string{"call refcount.read in=2b"}}}, "window not observed"},
	} {
		err := window{ops: tc.ops}.checkKnown("b.1_slo", segments)
		if (err != nil) != (tc.want != "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error with %q", name, err, tc.want)
		}
	}
}

func TestWindowReads(t *testing.T) {
	segments := []segment{{"s.2_segment-0000", 100}, {"s.2_segment-0001", 50}}
	reads := func(extents ...extent) objectOps { return objectOps{Requests: 1, Reads: extents} }
	for name, tc := range map[string]struct {
		first, second objectOps
		all, nothing  bool
	}{
		"both segments":                 {reads(extent{0, 100}), reads(extent{0, 4096}), true, false},
		"both in chunks or to the end":  {reads(extent{0, 64}, extent{64, 36}), reads(extent{0, 0}), true, false},
		"only the attributes":           {reads(), reads(), false, true},
		"no operation":                  {objectOps{}, objectOps{}, false, true},
		"one segment of two":            {reads(extent{0, 100}), reads(), false, false},
		"the first bytes of both":       {reads(extent{0, 10}), reads(extent{0, 10}), false, false},
		"both from beyond their end":    {reads(extent{200, 0}), reads(extent{200, 0}), false, false},
		"one whole and one from inside": {reads(extent{0, 100}), reads(extent{40, 0}), false, false},
	} {
		w := window{ops: map[string]objectOps{"m.1_slo": {Requests: 1}, segments[0].Object: tc.first, segments[1].Object: tc.second}}
		if all, nothing := w.readsAllOf(segments), w.readsNothingOf(segments); all != tc.all || nothing != tc.nothing {
			t.Errorf("%s: got all %t, nothing %t", name, all, nothing)
		}
	}
	if w := (window{}); w.readsAllOf(nil) || w.readsNothingOf(nil) {
		t.Error("an object without segments has reads of them")
	}
}

func TestParseReadOutBytesTellsZeroFromMissing(t *testing.T) {
	for report, want := range map[string]int64{
		`{"osd":{"op_r":3,"op_r_out_bytes":0}}`:       0,
		`{"osd":{"op_r":3,"op_r_out_bytes":9437184}}`: 9437184,
	} {
		if got, err := parseReadOutBytes([]byte(report)); err != nil || got != want {
			t.Errorf("%s = %d, %v, want %d", report, got, err, want)
		}
	}
	for _, report := range []string{``, `{}`, `{"osd":null}`, `{"osd":{}}`, `{"osd":{"op_r_out_bytes":null}}`, `{"osd":{"op_r_out_bytes":-1}}`, `{"osd":{"op_r_out_bytes":"9"}}`, `{"op_r_out_bytes":9}`} {
		if got, err := parseReadOutBytes([]byte(report)); err == nil {
			t.Errorf("%s read as %d", report, got)
		}
	}
}
