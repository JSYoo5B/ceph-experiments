package rgw_single_part_multipart_read_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"math/rand/v2"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

func TestRGWSinglePartMultipartNumberedRead(t *testing.T) {
	image := experiment.Image(t)
	const prefix = "quay.io/ceph/ceph:v"
	switch image {
	case prefix + "19.2.0", prefix + "20.2.5", prefix + "21.2.0":
	default:
		t.Fatalf("unsupported compatibility image %q", image)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	cluster, admin := harness.NewSingleImageCluster(t, ceph.Run, image, ceph.WithClusterConfig(ceph.ClusterConfig{}.WithOSDCount(1)))
	version := harness.ExecOutput(t, ctx, admin, "ceph", "--version")
	t.Log(version)
	if !strings.HasPrefix(version, "ceph version "+strings.TrimPrefix(image, prefix)+" ") {
		t.Fatal("unexpected Ceph version")
	}
	cert, roots := harness.RGWTestCertificate(t)
	gateway, err := rgw.Start(ctx, cluster, rgw.Config{TLS: cert})
	if err != nil {
		t.Fatal(err)
	}
	client := harness.RGWMultipartClient(t, ctx, gateway, roots)
	const bucket = "tc-numbered-read"
	if err := harness.RGWBackendBucketCreator(t, ctx, client)(bucket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 2*time.Minute)
		defer stop()
		if _, err := gateway.Admin(cleanup, "bucket", "rm", "--bucket", bucket, "--purge-objects"); err != nil {
			t.Error(err)
		}
	})

	rng := rand.New(rand.NewPCG(35, 71))
	data := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(rng.Uint32())
		}
		return b
	}
	check := func(name string, parts ...[]byte) bool {
		return t.Run(name, func(t *testing.T) {
			path := "/" + bucket + "/" + name
			upload(t, ctx, client, path, parts)
			read := func(method, suffix string) harness.RGWBackendResponse {
				t.Helper()
				t.Logf("%s %s%s", method, path, suffix)
				r := harness.RGWBackendSigned(t, ctx, client, "s3", method, path+suffix, nil, nil)
				t.Logf("HTTP %d length=%q parts=%q received=%d", r.Code, r.Headers.Get("Content-Length"), r.Headers.Get("X-Amz-Mp-Parts-Count"), len(r.Body))
				return r
			}
			if err := checkWhole(read("GET", ""), parts); err != nil {
				t.Fatal(err)
			}
			for i, part := range parts {
				suffix := "?partNumber=" + strconv.Itoa(i+1)
				get := read("GET", suffix)
				head := read("HEAD", suffix)
				if err := checkPart(get, head, part, len(parts)); err != nil {
					t.Fatalf("part %d: %v", i+1, err)
				}
			}
			if len(parts) == 2 {
				r := read("GET", "?partNumber=3")
				if err := checkOutOfRange(r.Code, harness.RGWBackendErrorCode(r.Body)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	if !check("control", data(5<<20), data(64<<10)) {
		t.Fatal("two-part control failed, single-part reads omitted")
	}
	check("single-small", data(64<<10))
	check("single-large", data(9<<20))
}

func upload(t *testing.T, ctx context.Context, client harness.S3HTTPClient, path string, parts [][]byte) {
	t.Helper()
	send := func(method, query string, body []byte) harness.RGWBackendResponse {
		t.Helper()
		r := harness.RGWBackendSigned(t, ctx, client, "s3", method, path+query, body, nil)
		harness.RGWBackendRequire(t, r, 200)
		return r
	}
	begin := send("POST", "?uploads", nil)
	var init struct {
		UploadID string `xml:"UploadId"`
	}
	if err := xml.Unmarshal(begin.Body, &init); err != nil || init.UploadID == "" {
		t.Fatalf("missing upload ID: %v", err)
	}
	query := "?uploadId=" + url.QueryEscape(init.UploadID)
	complete := false
	t.Cleanup(func() {
		if complete {
			return
		}
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		r := harness.RGWBackendSigned(t, cleanup, client, "s3", "DELETE", path+query, nil, nil)
		harness.RGWBackendRequire(t, r, 204)
	})
	var body strings.Builder
	body.WriteString("<CompleteMultipartUpload>")
	for i, part := range parts {
		r := send("PUT", query+"&partNumber="+strconv.Itoa(i+1), part)
		tag := r.Headers.Get("ETag")
		if tag == "" {
			t.Fatalf("part %d has no ETag", i+1)
		}
		fmt.Fprintf(&body, "<Part><PartNumber>%d</PartNumber><ETag>%s</ETag></Part>", i+1, tag)
	}
	body.WriteString("</CompleteMultipartUpload>")
	done := send("POST", query, []byte(body.String()))
	result, err := harness.RGWClassifyResultBody(done.Body, "CompleteMultipartUploadResult")
	if err != nil || result.Error {
		t.Fatalf("complete upload: code=%q error=%v", result.Code, err)
	}
	complete = true
}

func checkWhole(r harness.RGWBackendResponse, parts [][]byte) error {
	want := bytes.Join(parts, nil)
	if r.Code != 200 || r.Headers.Get("Content-Length") != strconv.Itoa(len(want)) || !bytes.Equal(r.Body, want) {
		return fmt.Errorf("whole GET: HTTP %d, length %q, received %d bytes, want %d original bytes", r.Code, r.Headers.Get("Content-Length"), len(r.Body), len(want))
	}
	if !strings.HasSuffix(strings.Trim(r.Headers.Get("ETag"), "\""), fmt.Sprintf("-%d", len(parts))) {
		return fmt.Errorf("whole GET: expected a multipart ETag for %d parts", len(parts))
	}
	return nil
}

func checkPart(get, head harness.RGWBackendResponse, want []byte, count int) error {
	checkHeaders := func(method string, r harness.RGWBackendResponse) error {
		if r.Code != 200 && r.Code != 206 {
			return fmt.Errorf("%s: HTTP %d", method, r.Code)
		}
		if r.Headers.Get("Content-Length") != strconv.Itoa(len(want)) || r.Headers.Get("X-Amz-Mp-Parts-Count") != strconv.Itoa(count) {
			return fmt.Errorf("%s: expected length %d and part count %d", method, len(want), count)
		}
		return nil
	}
	if err := checkHeaders("GET", get); err != nil {
		return err
	}
	if err := checkHeaders("HEAD", head); err != nil {
		return err
	}
	if !bytes.Equal(get.Body, want) {
		return fmt.Errorf("GET: body differs from uploaded part")
	}
	if len(head.Body) != 0 {
		return fmt.Errorf("HEAD: unexpected body")
	}
	return nil
}

func checkOutOfRange(status int, code string) error {
	if status != 400 || code != "InvalidPart" {
		return fmt.Errorf("part 3: HTTP %d %q, want 400 InvalidPart", status, code)
	}
	return nil
}
