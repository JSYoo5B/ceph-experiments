package single_part_multipart_read

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// readDeadline is the time that each read of a part gets. The largest answer is 9 MiB from
// a gateway on the same host.
const readDeadline = 30 * time.Second

// answer is what a GET or a HEAD of a part number returned.
type answer struct {
	Method string
	Part   int
	// Ended tells whether the whole answer arrived before the deadline. Without that, the
	// request has reached the gateway, and the other fields have what arrived. The status is
	// 0 if there was no response header.
	Ended      bool
	Status     int
	Length     int64
	PartsCount string
	Code       string
	// Bytes is the length of the body, and Right tells whether it is the part.
	Bytes int
	Right bool
	// Want is the length of the part.
	Want int
}

// isPart reports whether the answer is the part with this number of parts of the object. A
// HEAD has no body.
func (a answer) isPart(count string) bool {
	return a.Ended && (a.Status == http.StatusOK || a.Status == http.StatusPartialContent) &&
		a.Length == int64(a.Want) && a.PartsCount == count && (a.Method == http.MethodHead || a.Right)
}

func requirePart(t *testing.T, a answer, count string) {
	t.Helper()
	if !a.isPart(count) {
		t.Fatalf("control not established: the answer is not the part of an object with %s parts: %+v", count, a)
	}
}

// requireNoSuchPart requires the refusal of a part number after the last part. Another error
// does not show that the number is out of range.
func requireNoSuchPart(t *testing.T, a answer) {
	t.Helper()
	if !a.Ended || a.Status != http.StatusBadRequest || a.Code != "InvalidPart" {
		t.Fatalf("control not established: a part number after the last part is not refused with 400 InvalidPart: %+v", a)
	}
}

// readPart sends a GET or a HEAD of a part number. The request must reach the gateway,
// because nothing else says anything about it.
func readPart(lab *harness.Lab, method string, o object, part int) answer {
	lab.T.Helper()
	request, err := http.NewRequest(method, fmt.Sprintf("%s%s?partNumber=%d", lab.S3.Endpoint, o.path(), part), nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	harness.S3Sign(request, lab.S3, nil, time.Now().UTC(), "s3")
	var want []byte
	if part <= len(o.parts) {
		want = o.parts[part-1]
	}
	a, err := send(lab.Ctx, lab.S3.HTTP, request, readDeadline, want)
	a.Part = part
	lab.T.Logf("%s: %+v", o.name, a)
	if err != nil {
		lab.T.Fatalf("%s of part %d of %s: %v", method, part, o.name, err)
	}
	return a
}

// send sends the request and compares the body of the answer with want. It returns an error
// if the request failed before the deadline, or if it was not written to a connection until
// then.
func send(parent context.Context, client *http.Client, request *http.Request, deadline time.Duration, want []byte) (answer, error) {
	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	var written atomic.Bool
	trace := &httptrace.ClientTrace{WroteRequest: func(info httptrace.WroteRequestInfo) {
		if info.Err == nil {
			written.Store(true)
		}
	}}
	a := answer{Method: request.Method, Want: len(want)}
	response, err := client.Do(request.WithContext(httptrace.WithClientTrace(ctx, trace)))
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) && parent.Err() == nil && written.Load() {
			return a, nil
		}
		return a, fmt.Errorf("no answer, and the request was written to a connection: %t: %w", written.Load(), err)
	}
	a.Status, a.PartsCount = response.StatusCode, response.Header.Get("X-Amz-Mp-Parts-Count")
	a.Length, _ = strconv.ParseInt(response.Header.Get("Content-Length"), 10, 64)
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	a.Bytes = len(body)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) && parent.Err() == nil {
			return a, nil
		}
		return a, err
	}
	a.Ended, a.Code, a.Right = true, harness.S3ErrorCode(body), len(want) > 0 && bytes.Equal(body, want)
	return a, nil
}
