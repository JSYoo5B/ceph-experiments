package harness

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// ownBuckets runs S3OwnBuckets in a subtest whose creation of failAt fails
// (failAt empty: none fails) and returns the creations attempted and the
// buckets passed to teardown (nil when teardown never ran). The subtest ends
// right after the call, so its cleanups run as they do when a native case
// stops at a failed creation.
func ownBuckets(t *testing.T, failAt string, names ...string) (attempted, tornDown []string) {
	t.Helper()
	create := func(bucket string) error {
		attempted = append(attempted, bucket)
		if bucket == failAt {
			return errors.New("refused")
		}
		return nil
	}
	t.Run("case", func(t *testing.T) {
		err := S3OwnBuckets(t, create, func(created []string) { tornDown = append([]string{}, created...) }, names...)
		if (err != nil) != (failAt != "") {
			t.Errorf("S3OwnBuckets error %v with failAt %q", err, failAt)
		}
	})
	return attempted, tornDown
}

func TestOwnBucketsTearsDownOnlyCreatedBucketsAfterAFailedIntermediateCreate(t *testing.T) {
	attempted, tornDown := ownBuckets(t, "b", "a", "b", "c")
	if !slices.Equal(attempted, []string{"a", "b"}) {
		t.Errorf("attempted creations %v, want [a b]: creation must stop at the failed one", attempted)
	}
	if !slices.Equal(tornDown, []string{"a"}) {
		t.Errorf("teardown got %v, want exactly the created bucket [a]", tornDown)
	}
}

func TestOwnBucketsTearsDownEveryCreatedBucket(t *testing.T) {
	if _, tornDown := ownBuckets(t, "", "a", "b"); !slices.Equal(tornDown, []string{"a", "b"}) {
		t.Errorf("teardown got %v, want [a b]", tornDown)
	}
}

func TestOwnBucketsTearsDownNothingAfterAFailedFirstCreate(t *testing.T) {
	if _, tornDown := ownBuckets(t, "a", "a", "b"); tornDown == nil || len(tornDown) != 0 {
		t.Errorf("teardown got %v, want a call with no bucket", tornDown)
	}
}

func TestS3MultipartSendsThePartsInOrder(t *testing.T) {
	var got []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		query := r.URL.Query()
		got = append(got, fmt.Sprintf("%s id=%s part=%s class=%s %s", r.Method, query.Get("uploadId"), query.Get("partNumber"), r.Header.Get("X-Amz-Storage-Class"), body))
		switch {
		case query.Has("uploads"):
			_, _ = io.WriteString(w, "<InitiateMultipartUploadResult><UploadId>2~a+b/c</UploadId></InitiateMultipartUploadResult>")
		case r.Method == http.MethodPut:
			w.Header().Set("ETag", `"tag-`+query.Get("partNumber")+`"`)
		default:
			_, _ = io.WriteString(w, "<CompleteMultipartUploadResult></CompleteMultipartUploadResult>")
		}
	}))
	defer server.Close()
	S3Multipart(t, t.Context(), S3Client{Endpoint: server.URL, HTTP: server.Client()}, "/bucket/object", http.Header{"X-Amz-Storage-Class": {"COLD"}}, []byte("one"), []byte("two"))
	want := []string{
		"POST id= part= class=COLD ",
		"PUT id=2~a+b/c part=1 class= one",
		"PUT id=2~a+b/c part=2 class= two",
		`POST id=2~a+b/c part= class= <CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>"tag-1"</ETag></Part><Part><PartNumber>2</PartNumber><ETag>"tag-2"</ETag></Part></CompleteMultipartUpload>`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("requests %q, want %q", got, want)
	}
}
