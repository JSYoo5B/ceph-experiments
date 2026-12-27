package rgw_multipart_part_storage_class_test

import (
	"fmt"
	"net/http"
)

// mpRead is one GET or HEAD of a part number, as RGW answered it.
type mpRead struct {
	Method      string
	Part        int
	Status      int
	Length      int64
	PartsCount  string
	Code        string
	BodyMatches bool
}

func (r mpRead) String() string {
	return fmt.Sprintf("%s partNumber=%d status=%d content-length=%d parts-count=%q code=%q body-matches=%t",
		r.Method, r.Part, r.Status, r.Length, r.PartsCount, r.Code, r.BodyMatches)
}

// partOK reports whether a read of an existing part answered its bytes: a
// 206 (200 is also valid for a part read) whose length is the part's and,
// for a GET, whose body is the part.
func partOK(read mpRead, want []byte) bool {
	if read.Status != http.StatusPartialContent && read.Status != http.StatusOK {
		return false
	}
	if read.Length != int64(len(want)) || read.PartsCount != "2" {
		return false
	}
	return read.Method != http.MethodGet || read.BodyMatches
}

// invalidPart requires the S3 error code as well as the HTTP status.
func invalidPart(read mpRead) bool {
	return read.Method == http.MethodGet && read.Status == http.StatusBadRequest && read.Code == "InvalidPart"
}

// Each object supplies GET and HEAD for parts 1 and 2, then GET for
// part 3. HEAD carries no error document, so pair it with the GET.
func judgeParts(parts [][]byte, standard, cold [5]mpRead) ([]string, error) {
	if len(parts) != 2 {
		return nil, fmt.Errorf("need two parts")
	}
	var symptoms []string
	for _, reads := range [][5]mpRead{standard, cold} {
		if reads[4].Part != 3 || !invalidPart(reads[4]) {
			return nil, fmt.Errorf("out-of-range control: %s", reads[4])
		}
		for i, r := range reads[:4] {
			if r.Part != i/2+1 || r.Method != [2]string{http.MethodGet, http.MethodHead}[i%2] {
				return nil, fmt.Errorf("unexpected read: %s", r)
			}
		}
	}
	for i, part := range parts {
		j := 2 * i
		for _, r := range standard[j : j+2] {
			if !partOK(r, part) {
				return nil, fmt.Errorf("STANDARD control: %s", r)
			}
		}
		get, head := cold[j], cold[j+1]
		switch {
		case partOK(get, part) && partOK(head, part):
		case invalidPart(get) && head.Status == http.StatusBadRequest:
			symptoms = append(symptoms, fmt.Sprintf("COLD part %d: GET 400 InvalidPart, HEAD 400", i+1))
		default:
			return nil, fmt.Errorf("unexpected COLD responses: %s, %s", get, head)
		}
	}
	return symptoms, nil
}
