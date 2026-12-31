package encrypted_multipart_transition

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// selection is what a GET asks for, and the answer that a correct gateway gives: the
// status, for a range the Content-Range, and the bytes from offset Start of the object on.
type selection struct {
	Range        string
	Status       int
	ContentRange string
	Start        int
	Bytes        []byte
}

func wholeObject(data []byte) selection {
	return selection{Status: http.StatusOK, Bytes: data}
}

// byteRange selects the bytes from first to last, both included.
func byteRange(data []byte, first, last int) selection {
	return selection{
		Range: fmt.Sprintf("bytes=%d-%d", first, last), Status: http.StatusPartialContent,
		ContentRange: fmt.Sprintf("bytes %d-%d/%d", first, last, len(data)), Start: first, Bytes: data[first : last+1],
	}
}

// answer is what the gateway answered to one GET.
type answer struct {
	want         selection
	Status       int
	ContentRange string
	Length       int
	// Mismatch is the object offset of the first byte that differs from the
	// expected bytes, or -1 when the body and the expected bytes are equal.
	Mismatch int
	// Err is a transport failure, such as a body cut off after the headers.
	Err string
}

// newAnswer compares an answer with want. err is the transport failure of the
// request or of reading its body, and body what arrived before it.
func newAnswer(want selection, status int, contentRange string, body []byte, err error) answer {
	a := answer{want: want, Status: status, ContentRange: contentRange, Length: len(body), Mismatch: -1}
	if err != nil {
		a.Err = err.Error()
	}
	if i := firstDifference(body, want.Bytes); i >= 0 {
		a.Mismatch = want.Start + i
	}
	return a
}

// firstDifference returns the index of the first byte at which got and want
// differ, the shorter length when one is a prefix of the other, or -1 when
// they are equal.
func firstDifference(got, want []byte) int {
	for i := range min(len(got), len(want)) {
		if got[i] != want[i] {
			return i
		}
	}
	if len(got) != len(want) {
		return min(len(got), len(want))
	}
	return -1
}

// complete tells whether the answer has the right status, range and length, so that only
// its bytes can be wrong.
func (a answer) complete() bool {
	return a.Err == "" && a.Status == a.want.Status && (a.want.ContentRange == "" || a.ContentRange == a.want.ContentRange) && a.Length == len(a.want.Bytes)
}

// exact tells whether the answer is complete and has the right bytes.
func (a answer) exact() bool { return a.complete() && a.Mismatch < 0 }

func (a answer) String() string {
	s := fmt.Sprintf("GET %q status=%d content-range=%q bytes=%d first-mismatch=%d", a.want.Range, a.Status, a.ContentRange, a.Length, a.Mismatch)
	if a.Err != "" {
		s += fmt.Sprintf(" transport-error=%q", a.Err)
	}
	return s
}

func requireExact(t *testing.T, answers ...answer) {
	t.Helper()
	for _, a := range answers {
		if !a.exact() {
			t.Fatalf("control not established: %v", a)
		}
	}
}

// read sends one GET. A transport failure is recorded and does not end the test, because a
// gateway that fails while it decrypts can cut the body off after the headers.
func read(lab *harness.Lab, o object, want selection) answer {
	lab.T.Helper()
	get := func() answer {
		request, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+o.path(), nil)
		if err != nil {
			lab.T.Fatal(err)
		}
		for key, values := range o.encryption {
			request.Header[key] = slices.Clone(values)
		}
		if want.Range != "" {
			request.Header.Set("Range", want.Range)
		}
		harness.S3Sign(request, lab.S3, nil, time.Now().UTC(), "s3")
		response, err := lab.S3.HTTP.Do(request)
		if err != nil {
			return newAnswer(want, 0, "", nil, err)
		}
		defer func() { _ = response.Body.Close() }()
		body, err := io.ReadAll(response.Body)
		return newAnswer(want, response.StatusCode, response.Header.Get("Content-Range"), body, err)
	}
	a := get()
	lab.T.Logf("%s: %v exact=%t", o.path(), a, a.exact())
	return a
}
