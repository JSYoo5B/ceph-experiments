package suspended_conditional_writes_test

import (
	"bytes"
	"fmt"
	"net/http"
	"regexp"
)

// condWrongETag is a well-formed ETag that no object written by the test has.
const condWrongETag = `"00000000000000000000000000000000"`

// condValidatorPattern is the strong ETag RGW returns for an object: the
// quoted MD5 of a single PUT, or of the part ETags with a part count for a
// completed multipart upload.
var condValidatorPattern = regexp.MustCompile(`^"[0-9a-f]{32}(?:-[1-9][0-9]{0,4})?"$`)

// condValidator reports whether etag can stand as the If-Match validator of
// a step. A missing or malformed value would send an empty or meaningless
// precondition, which a gateway can ignore and still answer 200.
func condValidator(etag string) bool {
	return condValidatorPattern.MatchString(etag) && etag != condWrongETag
}

// condResult is the native answer to one conditional write.
type condResult struct {
	Code    int
	ErrCode string
}

// condObject is what a fresh signed GET of a key returns; Data is nil when
// the key has no current version (404 NoSuchKey).
type condObject struct {
	Data      []byte
	ETag      string
	VersionID string
}

// condWrite is one conditional write with the object that a GET returned before
// and after it.
type condWrite struct {
	Name          string
	Suspended     bool
	Got, Want     condResult
	Before, After condObject
	Payload       []byte
}

// judgeWrites returns a symptom for each write in a suspended bucket that was
// answered 412 instead of a success or 404. Any other unexpected answer is an
// error. An accepted write must read back its bytes, and a refused one must
// leave the same version readable, even if the answer itself is unexpected.
func judgeWrites(writes ...condWrite) ([]string, error) {
	var symptoms []string
	for _, w := range writes {
		got, want := w.Got, w.Want
		if got.Code == http.StatusOK {
			if !bytes.Equal(w.After.Data, w.Payload) {
				return nil, fmt.Errorf("%s: accepted bytes did not read back", w.Name)
			}
		} else if !bytes.Equal(w.After.Data, w.Before.Data) || w.After.ETag != w.Before.ETag || w.After.VersionID != w.Before.VersionID {
			return nil, fmt.Errorf("%s: refused write changed the key", w.Name)
		}
		switch {
		case got == want:
		case w.Suspended && got == (condResult{http.StatusPreconditionFailed, "PreconditionFailed"}) && (want.Code == http.StatusOK || want.Code == http.StatusNotFound):
			symptoms = append(symptoms, fmt.Sprintf("%s: 412 instead of %d", w.Name, want.Code))
		default:
			return nil, fmt.Errorf("%s: status %d %q, want %d %q", w.Name, got.Code, got.ErrCode, want.Code, want.ErrCode)
		}
	}
	return symptoms, nil
}
