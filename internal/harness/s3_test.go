package harness

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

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
