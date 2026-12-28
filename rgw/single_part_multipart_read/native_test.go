package single_part_multipart_read_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
)

const (
	spBucket = "tc-single-part"
	// Each numbered read has its own deadline. The largest answer is 9 MiB
	// from a gateway on the same host.
	spReadDeadline = 30 * time.Second
	// The window over which a gateway that did not answer is measured.
	spStallWindow = 3 * time.Second
)

// spObject is one object of the experiment, uploaded in parts.
type spObject struct {
	name  string
	parts [][]byte
}

// A part is striped in 4 MiB objects: 64 KiB is one stripe, 9 MiB is three.
// 5 MiB is the smallest valid non-final part.
var (
	spSmall   = spObject{"single-small", [][]byte{fill("the only part, one stripe\n", 64<<10)}}
	spLarge   = spObject{"single-large", [][]byte{fill("THE ONLY PART, THREE STRIPES\n", 9<<20)}}
	spControl = spObject{"two-parts", [][]byte{fill("first part of the control\n", 5<<20), fill("SECOND PART\n", 64<<10)}}
)

func fill(text string, size int) []byte {
	return bytes.Repeat([]byte(text), size/len(text)+1)[:size]
}

// TestRGWSinglePartMultipartNumberedRead reports whether the only part of a
// completed multipart upload in the default storage class cannot be read
// with GET and HEAD ?partNumber=1: the part's length, a part count of 1 and,
// for a GET, its bytes.
func TestRGWSinglePartMultipartNumberedRead(t *testing.T) {
	// Given completed multipart objects that read back whole: one of a single
	// one-stripe part, one of a single three-stripe part, and a control of two
	// parts whose numbered reads answer.
	lab := harness.Start(t)
	c := newSPCase(t, lab)
	c.upload(t, spSmall)
	c.upload(t, spLarge)
	c.upload(t, spControl)
	c.requireNumberedReads(t, spControl)

	// When part 1 of each single-part object is read with GET and then HEAD,
	// each with its own deadline.
	small := c.readOnlyPart(t, spSmall)
	large := c.readOnlyPart(t, spLarge)

	// Then an affected gateway does not end the read, or answers something else
	// than the part, and a fixed one returns the part.
	lab.Report(judge(small, large))
}

func newSPCase(t *testing.T, lab *harness.Lab) *spCase {
	t.Helper()
	ticks, err := strconv.ParseUint(lab.ExecIn(lab.Gateway, "getconf", "CLK_TCK"), 10, 64)
	if err != nil || ticks == 0 {
		t.Fatalf("unavailable prerequisite: the gateway's clock tick rate cannot be read: %v", err)
	}
	lab.OwnBuckets(spBucket)
	return &spCase{lab: lab, ticks: ticks}
}

// requireNumberedReads is the control: numbered reads work on this gateway at
// all, and the part number after the last part is refused.
func (c *spCase) requireNumberedReads(t *testing.T, o spObject) {
	t.Helper()
	for i, part := range o.parts {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			if err := judgeControlPart(c.readPart(t, method, o.name, i+1, part), len(part)); err != nil {
				t.Error(err)
			}
		}
	}
	if err := judgeBeyond(c.readPart(t, http.MethodGet, o.name, len(o.parts)+1, nil)); err != nil {
		t.Error(err)
	}
	if t.Failed() {
		t.Fatal("control failed: the single-part objects were not read")
	}
}

// readOnlyPart reads part 1 of o with GET and HEAD, and then part 2, which does
// not exist. A request that did not end may still hold a gateway thread, so o
// is not read again after one, and every read left out gets its own line.
func (c *spCase) readOnlyPart(t *testing.T, o spObject) objectReads {
	t.Helper()
	part := o.parts[0]
	reads := objectReads{Name: o.name, Size: len(part)}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		before, err := c.process(t)
		if err != nil {
			t.Fatalf("another fault: the gateway process cannot be read before the %s: %v", method, err)
		}
		read := partRead{spRead: c.readPart(t, method, o.name, 1, part)}
		if read.TimedOut {
			read.Stall = c.stall(t, before)
			c.unanswered++
		}
		reads.Part = append(reads.Part, read)
		if !read.ended() {
			if method == http.MethodGet {
				t.Logf("RGW_SP read object=%s %s", o.name, spRead{Method: http.MethodHead, Part: 1,
					NotSent: "the GET of part 1 did not end; HEAD is untested for this object"})
			}
			t.Logf("RGW_SP read object=%s %s", o.name, spRead{Method: http.MethodGet, Part: 2,
				NotSent: "a read of part 1 did not end; the refusal of part 2 is untested for this object"})
			return reads
		}
		c.requireHealthy(t, o, method, before)
	}
	beyond := c.readPart(t, http.MethodGet, o.name, 2, nil)
	reads.Beyond = &beyond
	return reads
}

// requireHealthy requires after a read of part 1 with method that the same
// gateway process still answers the whole object.
func (c *spCase) requireHealthy(t *testing.T, o spObject, method string, before spProcess) {
	t.Helper()
	after, err := c.process(t)
	whole := c.signed(t, http.MethodGet, "/"+spBucket+"/"+o.name, nil)
	if err != nil || after.Start != before.Start || whole.Code != http.StatusOK || !bytes.Equal(whole.Body, o.parts[0]) {
		t.Fatalf("another fault: after the %s of part 1 the gateway is not the same healthy process (process error %v, start %d then %d, whole GET %d)",
			method, err, before.Start, after.Start, whole.Code)
	}
}

// spCase is the gateway with the bucket of the experiment.
type spCase struct {
	lab *harness.Lab
	// ticks is the clock tick rate of the gateway's CPU times.
	ticks uint64
	// unanswered counts the numbered reads that hit their deadline.
	unanswered int
}

func (c *spCase) signed(t *testing.T, method, path string, payload []byte) harness.S3Response {
	t.Helper()
	return harness.S3Do(t, c.lab.Ctx, c.lab.S3, "s3", method, path, payload, nil)
}

// upload stores o and requires that it is a completed multipart upload of the
// intended number of parts, and reads back whole.
func (c *spCase) upload(t *testing.T, o spObject) {
	t.Helper()
	path := "/" + spBucket + "/" + o.name
	harness.S3Multipart(t, c.lab.Ctx, c.lab.S3, path, nil, o.parts...)
	head := c.signed(t, http.MethodHead, path, nil)
	harness.S3Require(t, head, http.StatusOK)
	etag := strings.Trim(head.Headers.Get("ETag"), `"`)
	whole := bytes.Join(o.parts, nil)
	got := c.signed(t, http.MethodGet, path, nil)
	rules := c.manifestParts(t, o.name)
	t.Logf("RGW_SP object=%s parts=%d etag-suffix=%q manifest-rule-start-parts=%v get=%d bytes=%d matches=%t",
		o.name, len(o.parts), etag[strings.LastIndexByte(etag, '-')+1:], rules, got.Code, len(got.Body), bytes.Equal(got.Body, whole))
	if !strings.HasSuffix(etag, fmt.Sprintf("-%d", len(o.parts))) || len(rules) == 0 || rules[0] != 1 || got.Code != http.StatusOK || !bytes.Equal(got.Body, whole) {
		t.Fatalf("condition not established: %s is not a readable multipart object of %d parts", o.name, len(o.parts))
	}
}

// manifestParts reads the object's manifest with radosgw-admin and returns
// the first part number of each of its rules.
func (c *spCase) manifestParts(t *testing.T, object string) []int {
	t.Helper()
	var stat struct {
		Manifest struct {
			Rules []struct {
				Val struct {
					StartPart int `json:"start_part_num"`
				} `json:"val"`
			} `json:"rules"`
		} `json:"manifest"`
	}
	if err := json.Unmarshal(harness.RGWAdmin(t, c.lab.Ctx, c.lab.Gateway, "object", "stat", "--bucket", spBucket, "--object", object), &stat); err != nil {
		t.Fatalf("object stat %s: %v", object, err)
	}
	parts := []int{}
	for _, rule := range stat.Manifest.Rules {
		parts = append(parts, rule.Val.StartPart)
	}
	return parts
}

// readPart sends one GET or HEAD of a part number with its own deadline and
// records the answer, or the phase in which the deadline ended.
func (c *spCase) readPart(t *testing.T, method, object string, part int, want []byte) spRead {
	t.Helper()
	request, err := http.NewRequest(method, fmt.Sprintf("%s/%s/%s?partNumber=%d", c.lab.S3.Endpoint, spBucket, object, part), nil)
	if err != nil {
		t.Fatal(err)
	}
	harness.S3Sign(request, c.lab.S3, nil, time.Now().UTC(), "s3")
	read := sendPartRead(c.lab.Ctx, c.lab.S3.HTTP, request, spRead{Method: method, Part: part, Deadline: spReadDeadline}, want, harness.S3ErrorCode)
	t.Logf("RGW_SP read object=%s %s", object, read)
	return read
}

// process reads process 1 of the gateway container, the radosgw process.
// It reports a gateway that cannot be read instead of stopping the test.
func (c *spCase) process(t *testing.T) (spProcess, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(c.lab.Ctx, 30*time.Second)
	defer cancel()
	code, reader, err := c.lab.Gateway.Exec(ctx, []string{"cat", "/proc/1/stat"}, tcexec.Multiplexed())
	if err != nil {
		return spProcess{}, err
	}
	data, err := io.ReadAll(reader)
	if err != nil || code != 0 {
		return spProcess{}, fmt.Errorf("read /proc/1/stat: exit %d: %v", code, err)
	}
	return parseProcessStat(string(data))
}

// stall measures the gateway after a part read that got no answer.
func (c *spCase) stall(t *testing.T, before spProcess) *spStall {
	t.Helper()
	first, err := c.process(t)
	if err != nil {
		t.Logf("RGW_SP stall: the gateway process cannot be read: %v", err)
		return nil
	}
	started := time.Now()
	select {
	case <-time.After(spStallWindow):
	case <-c.lab.Ctx.Done():
		return nil
	}
	second, err := c.process(t)
	if err != nil {
		t.Logf("RGW_SP stall: the gateway process cannot be read: %v", err)
		return nil
	}
	s := &spStall{Before: before, First: first, Second: second, Window: time.Since(started), TicksPerSecond: c.ticks, Earlier: c.unanswered}
	t.Logf("RGW_SP stall start=%d,%d,%d cpu-ticks=%d,%d,%d window=%s ticks-per-second=%d process-busy=%.2f earlier-unanswered=%d",
		before.Start, first.Start, second.Start, before.CPU, first.CPU, second.CPU, s.Window.Round(time.Millisecond), c.ticks, s.busy(), c.unanswered)
	return s
}
