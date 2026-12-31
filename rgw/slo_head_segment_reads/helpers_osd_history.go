package slo_head_segment_reads

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// osdOp is one client operation of an OSD's op history: the request ID, the
// pool and the object it addressed, and its sub-operations as the OSD prints
// them, such as "getxattrs" or "read 0~3145728". An operation on a PG, such
// as an object listing, has no object. Unread is empty for an operation
// whose object and sub-operations were read, and otherwise says why they
// were not.
type osdOp struct {
	ReqID  string
	Pool   int64
	Object string
	Subs   []string
	Unread string
}

// opHistory is one dump_historic_ops report: the number of entries the
// history keeps (Size), the number it holds (Total) and its client
// operations.
type opHistory struct {
	Size  int
	Total int
	Ops   []osdOp
}

// parseOpHistory reads one dump_historic_ops report. The report must carry
// its size and its op list, which may be empty but not absent or null, and
// every entry a description. An entry that is not a client operation
// (osd_op) is counted and skipped. A client operation must name its request
// and its pool; one whose object or sub-operations cannot be read is kept
// as unread, so windowOps can refuse it in the pool it observes and an
// operation the history could not describe never reads as one that did not
// happen.
func parseOpHistory(report []byte) (opHistory, error) {
	var raw struct {
		Size *int `json:"size"`
		Ops  *[]struct {
			Description *string `json:"description"`
		} `json:"ops"`
	}
	if err := json.Unmarshal(report, &raw); err != nil {
		return opHistory{}, fmt.Errorf("op history: %w", err)
	}
	if raw.Size == nil || raw.Ops == nil {
		return opHistory{}, fmt.Errorf("op history: the size or the op list is missing")
	}
	history := opHistory{Size: *raw.Size, Total: len(*raw.Ops)}
	for i, entry := range *raw.Ops {
		if entry.Description == nil || *entry.Description == "" {
			return opHistory{}, fmt.Errorf("op history: entry %d has no description", i)
		}
		if !strings.HasPrefix(*entry.Description, "osd_op(") {
			continue
		}
		op, err := parseOSDOp(*entry.Description)
		if err != nil {
			return opHistory{}, fmt.Errorf("op history: entry %d: %w", i, err)
		}
		history.Ops = append(history.Ops, op)
	}
	return history, nil
}

// parseOSDOp reads the description of a client operation:
//
//	osd_op(<reqid> <pool>.<pg> <pool>:<hash>:<namespace>:<key>:<name>:<snap> [<sub>,...] snapc ...)
//
// The name is empty for an operation on the PG. A description without a
// request ID or a pool is an error. One whose object or sub-operations do
// not have this form, such as an operation the OSD recorded before decoding
// it, is returned as unread.
func parseOSDOp(description string) (osdOp, error) {
	body, ok := strings.CutPrefix(description, "osd_op(")
	if !ok || !strings.HasSuffix(body, ")") {
		return osdOp{}, fmt.Errorf("client operation %q: not an osd_op(...)", description)
	}
	reqid, rest, _ := strings.Cut(body, " ")
	pgid, rest, _ := strings.Cut(strings.TrimSuffix(rest, ")"), " ")
	poolText, _, ok := strings.Cut(pgid, ".")
	pool, err := strconv.ParseInt(poolText, 10, 64)
	if reqid == "" || !ok || err != nil {
		return osdOp{}, fmt.Errorf("client operation %q: no request ID or no PG of a pool", description)
	}
	op := osdOp{ReqID: reqid, Pool: pool}
	unread := func(reason string) (osdOp, error) {
		op.Unread = fmt.Sprintf("%s: %s", reason, description)
		return op, nil
	}
	open := strings.Index(rest, " [")
	if open < 0 {
		return unread("no sub-operations")
	}
	closing := strings.Index(rest[open:], "] snapc ")
	if closing < 0 {
		return unread("the sub-operations do not end")
	}
	object := strings.Split(rest[:open], ":")
	if len(object) != 6 || object[0] != poolText {
		return unread("the object is not <pool>:<hash>:<namespace>:<key>:<name>:<snap> of the PG's pool")
	}
	op.Object, op.Subs = object[4], strings.Split(rest[open+2:open+closing], ",")
	for i, sub := range op.Subs {
		op.Subs[i] = strings.TrimSpace(sub)
		if op.Subs[i] == "" {
			op.Object, op.Subs = "", nil
			return unread("an empty sub-operation")
		}
	}
	return op, nil
}

// extent is the byte range one read sub-operation asks for. A length of
// zero asks for everything from the offset to the end of the object.
type extent struct{ Off, Len int64 }

// within returns the bytes [start, end) of an object of size bytes that the
// read returns: the OSD reads to the end of the object for a length of
// zero, and cuts a read off at the end of the object. A read that starts at
// or beyond the end returns nothing.
func (e extent) within(size int64) (start, end int64) {
	if e.Off >= size {
		return size, size
	}
	if e.Len == 0 || e.Len > size-e.Off {
		return e.Off, size
	}
	return e.Off, e.Off + e.Len
}

// metadataCall is the one object class method the case knows to return no
// object data: version.read, which reads the object's version from one of
// its attributes. Any other method may read the object's data inside the
// OSD without returning it, so it is not classified.
const metadataCall = "call version.read"

// sizeSuffix matches the size of the input a sub-operation carries.
var sizeSuffix = regexp.MustCompile(`^in=[0-9]+b$`)

// parseSub classifies one sub-operation by its whole text, as the OSD
// prints it for an operation it has not executed yet. "read
// <offset>~<length>" is a data read of that extent. "getxattrs", "stat" and
// "call version.read", the last with the size of its input, read attributes
// and the object's size and return no extent. Everything else is returned
// as other, because the case cannot say what it read of the object: a call
// of another method or of no named method, a read in another form or with
// anything after its extent, and every other sub-operation.
func parseSub(sub string) (read *extent, other bool) {
	fields := strings.Fields(sub)
	switch {
	case sub == "getxattrs" || sub == "stat":
		return nil, false
	case strings.Join(fields[:min(2, len(fields))], " ") == metadataCall:
		return nil, len(fields) > 3 || (len(fields) == 3 && !sizeSuffix.MatchString(fields[2]))
	case len(fields) != 2 || fields[0] != "read":
		return nil, true
	}
	offText, lenText, ok := strings.Cut(fields[1], "~")
	off, errOff := strconv.ParseUint(offText, 10, 63)
	length, errLen := strconv.ParseUint(lenText, 10, 63)
	if !ok || errOff != nil || errLen != nil {
		return nil, true
	}
	return &extent{Off: int64(off), Len: int64(length)}, false
}

// objectOps is what one window recorded on one object of the data pool: the
// number of client operations, the extents of their data reads and the
// sub-operations that are neither a data read nor a metadata read.
type objectOps struct {
	Requests int
	Reads    []extent
	Other    []string
}

// covers reports whether the reads together return every byte of an object
// of size bytes.
func (o objectOps) covers(size int64) bool {
	type span struct{ start, end int64 }
	spans := make([]span, len(o.Reads))
	for i, read := range o.Reads {
		spans[i].start, spans[i].end = read.within(size)
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	var end int64
	for _, s := range spans {
		if s.start > end {
			break
		}
		end = max(end, s.end)
	}
	return size > 0 && end >= size
}

// readOutDelta returns how many bytes the OSD returned for reads between
// two samples of its counter. A counter that went down was reset between
// them, so the samples say nothing about the window.
func readOutDelta(before, after int64) (int64, error) {
	if before < 0 || after < before {
		return 0, fmt.Errorf("window not observed: the counter of bytes returned for reads went from %d to %d", before, after)
	}
	return after - before, nil
}

// windowOps returns, per object of the data pool, the client operations of
// history that seen does not hold yet, and adds them to seen, which counts the
// operations by their request ID. The window is closed by the marker: an
// operation on the object marker of the data pool, which the test sends after
// the response to its request, must be among the new operations exactly once,
// and is left out of the result. An operation on a PG of the data pool is
// returned under the empty object name. A history that holds as many entries
// as it keeps may have dropped one, a window without its marker has not caught
// up with the request, and a new operation of the data pool that was not read
// could be anything, so all three are errors. So is a history that no longer
// holds an operation of seen: it was reset or has dropped entries, and may
// have dropped one of the window too. A request ID that comes again in the
// window could hide an operation, which is an error too. Before the window it
// is none: a client sends an operation again while a new pool is created.
func windowOps(history opHistory, seen map[string]int, pool int64, marker string) (map[string]objectOps, error) {
	if history.Total >= history.Size {
		return nil, fmt.Errorf("window not observed: the op history holds %d entries of the %d it keeps, so it may have dropped one", history.Total, history.Size)
	}
	present := countRequests(history)
	for reqid, count := range present {
		if count > max(1, seen[reqid]) {
			return nil, fmt.Errorf("window not observed: duplicate request ID %s", reqid)
		}
	}
	for reqid, count := range seen {
		if present[reqid] < count {
			return nil, fmt.Errorf("window not observed: the op history no longer holds the operation %s, so it was reset or has dropped entries", reqid)
		}
	}
	window, markers := map[string]objectOps{}, 0
	for _, op := range history.Ops {
		if seen[op.ReqID] > 0 {
			continue
		}
		seen[op.ReqID] = 1
		if op.Pool != pool {
			continue
		}
		if op.Unread != "" {
			return nil, fmt.Errorf("window not observed: an operation of the data pool was not read: %s", op.Unread)
		}
		if op.Object == marker {
			markers++
			continue
		}
		object := window[op.Object]
		object.Requests++
		for _, sub := range op.Subs {
			read, other := parseSub(sub)
			switch {
			case other:
				object.Other = append(object.Other, sub)
			case read != nil:
				object.Reads = append(object.Reads, *read)
			}
		}
		window[op.Object] = object
	}
	if markers != 1 {
		return nil, fmt.Errorf("window not observed: the op history has %d new operations on the marker %s, want 1", markers, marker)
	}
	return window, nil
}

// countRequests returns how often the history holds each request ID.
func countRequests(history opHistory) map[string]int {
	count := make(map[string]int, len(history.Ops))
	for _, op := range history.Ops {
		count[op.ReqID]++
	}
	return count
}

// parseReadOutBytes reads the counter of bytes the OSD returned to its
// clients for reads from a "perf dump osd" report. Zero is a count; a
// missing or null counter is not.
func parseReadOutBytes(report []byte) (int64, error) {
	var raw struct {
		OSD *struct {
			OutBytes *int64 `json:"op_r_out_bytes"`
		} `json:"osd"`
	}
	if err := json.Unmarshal(report, &raw); err != nil {
		return 0, fmt.Errorf("perf dump: %w", err)
	}
	if raw.OSD == nil || raw.OSD.OutBytes == nil || *raw.OSD.OutBytes < 0 {
		return 0, fmt.Errorf("perf dump: no osd.op_r_out_bytes counter")
	}
	return *raw.OSD.OutBytes, nil
}
