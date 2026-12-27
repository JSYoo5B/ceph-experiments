package rgw_single_part_multipart_read_test

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

func TestRGWSinglePartMultipartNumberedRead(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	cluster, admin := harness.NewSingleImageCluster(t, ceph.Run, image, ceph.WithClusterConfig(ceph.ClusterConfig{}.WithOSDCount(1)))
	version := harness.ExecOutput(t, ctx, admin, "ceph", "--version")
	t.Log(version)
	if err := checkVersion(image, version); err != nil {
		t.Fatal(err)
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
		passed := false
		ok := t.Run(name, func(t *testing.T) {
			path := "/" + bucket + "/" + name
			upload(t, ctx, client, path, parts)
			stat := harness.RGWBackendAdmin(t, ctx, gateway, "object", "stat", "--bucket", bucket, "--object", name)
			if err := checkManifest(stat); err != nil {
				t.Fatal(err)
			}
			read := func(method, suffix string) harness.RGWBackendResponse {
				t.Helper()
				t.Logf("%s %s%s", method, path, suffix)
				req, err := http.NewRequestWithContext(ctx, method, client.Endpoint+path+suffix, nil)
				if err != nil {
					t.Fatal(err)
				}
				harness.S3FeatureSign(req, client, nil, time.Now().UTC(), "s3")
				r, err := sendRead(client.HTTP, req)
				if err != nil {
					t.Fatalf("%s %s%s: %v", method, path, suffix, err)
				}
				t.Logf("HTTP %d length=%q parts=%q received=%d", r.Code, r.Headers.Get("Content-Length"), r.Headers.Get("X-Amz-Mp-Parts-Count"), len(r.Body))
				return r
			}
			whole := read("GET", "")
			if err := checkWhole(whole, parts); err != nil {
				t.Fatal(err)
			}
			metadata := read("HEAD", "")
			if err := checkMetadata(whole, metadata); err != nil {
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
			next := len(parts) + 1
			r := read("GET", "?partNumber="+strconv.Itoa(next))
			if err := checkOutOfRange(r); err != nil {
				t.Fatalf("part %d: %v", next, err)
			}
			passed = true
		})
		return ok && passed
	}
	if !check("control", data(5<<20), data(64<<10)) {
		t.Fatal("two-part control failed, single-part reads omitted")
	}
	if !check("single-small", data(64<<10)) {
		t.Fatal("small object check failed or omitted")
	}
	if !check("single-large", data(9<<20)) {
		t.Fatal("large object check failed or omitted")
	}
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

func checkMetadata(whole, head harness.RGWBackendResponse) error {
	if head.Code != 200 || len(head.Body) != 0 {
		return errors.New("expected HTTP 200 and no body for whole HEAD")
	}
	for _, key := range []string{"ETag", "Content-Length"} {
		if head.Headers.Get(key) == "" || head.Headers.Get(key) != whole.Headers.Get(key) {
			return fmt.Errorf("whole HEAD: missing or mismatched %s", key)
		}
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

func checkOutOfRange(r harness.RGWBackendResponse) error {
	result, err := harness.RGWClassifyResultBody(r.Body, "")
	if r.Code != 400 || err != nil || !result.Error || result.Code != "InvalidPart" {
		return fmt.Errorf("HTTP %d %q, want 400 InvalidPart", r.Code, result.Code)
	}
	return nil
}

func checkManifest(stat []byte) error {
	var object struct {
		Manifest struct {
			Rules []struct {
				Val struct {
					StartPart int `json:"start_part_num"`
				}
			}
		}
	}
	if err := json.Unmarshal(stat, &object); err != nil {
		return fmt.Errorf("object stat: %w", err)
	}
	if len(object.Manifest.Rules) == 0 || object.Manifest.Rules[0].Val.StartPart != 1 {
		return errors.New("expected a multipart manifest starting at part 1")
	}
	return nil
}

var numericTag = regexp.MustCompile(`^[0-9]+[.][0-9]+[.][0-9]+$`)

// Allow local image names while checking the build before starting RGW.
func checkVersion(image, version string) error {
	var major, minor, patch uint
	if n, _ := fmt.Sscanf(version, "ceph version %d.%d.%d", &major, &minor, &patch); n != 3 || major < 19 || major == 19 && minor < 2 {
		return errors.New("expected a Ceph build from 19.2.0 or later")
	}
	if tag, official := strings.CutPrefix(image, "quay.io/ceph/ceph:v"); official {
		if numericTag.MatchString(tag) && tag != fmt.Sprintf("%d.%d.%d", major, minor, patch) {
			return errors.New("Ceph version differs from image tag")
		}
	}
	return nil
}

func sendRead(client *http.Client, req *http.Request) (harness.RGWBackendResponse, error) {
	var written atomic.Bool
	trace := &httptrace.ClientTrace{WroteRequest: func(info httptrace.WroteRequestInfo) {
		if info.Err == nil {
			written.Store(true)
		}
	}}
	resp, err := client.Do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if err != nil {
		phase := "before confirmed write"
		if written.Load() {
			phase = "after write, before response headers"
		}
		return harness.RGWBackendResponse{}, fmt.Errorf("transport %s: %w", phase, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return harness.RGWBackendResponse{}, fmt.Errorf("transport reading HTTP %d body after %d bytes: %w", resp.StatusCode, len(body), err)
	}
	if resp.StatusCode == 0 {
		return harness.RGWBackendResponse{}, errors.New("missing HTTP status")
	}
	return harness.RGWBackendResponse{Code: resp.StatusCode, Headers: resp.Header, Body: body}, nil
}
