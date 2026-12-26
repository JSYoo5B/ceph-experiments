package harness

import (
	"context"
	"encoding/xml"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

// RGWVersionBuckets starts a gateway and purges each owned bucket with all
// its versions before the cluster shuts down.
func RGWVersionBuckets(t *testing.T, ctx context.Context, cluster *ceph.Container, buckets ...string) (*rgw.Gateway, S3HTTPClient) {
	t.Helper()
	gateway, err := rgw.Start(ctx, cluster, rgw.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("gateway: %s", ExecOutput(t, ctx, gateway, "radosgw", "--version"))
	endpoint, err := gateway.S3Endpoint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	client := S3HTTPClient{Endpoint: endpoint, Region: gateway.Region, AccessKey: gateway.AccessKey, SecretKey: gateway.SecretKey, HTTP: &http.Client{Timeout: 30 * time.Second}}
	purge := func(created []string) {
		for _, bucket := range created {
			clean, cancel := context.WithTimeout(context.Background(), time.Minute)
			_, err := gateway.Admin(clean, "bucket", "rm", "--bucket", strings.TrimPrefix(bucket, "/"), "--purge-objects")
			cancel()
			if err != nil {
				t.Errorf("purge %s: %v", bucket, err)
			}
		}
	}
	if err := RGWOwnBuckets(t, RGWBackendBucketCreator(t, ctx, client), purge, buckets...); err != nil {
		t.Fatal(err)
	}
	return gateway, client
}

// RGWSetVersioning changes versioning and checks the state returned by S3.
func RGWSetVersioning(t *testing.T, ctx context.Context, client S3HTTPClient, bucket, status string) {
	t.Helper()
	path := "/" + strings.TrimPrefix(bucket, "/") + "?versioning"
	body := []byte("<VersioningConfiguration><Status>" + status + "</Status></VersioningConfiguration>")
	RGWBackendRequire(t, RGWBackendSigned(t, ctx, client, "s3", http.MethodPut, path, body, nil), http.StatusOK)
	r := RGWBackendSigned(t, ctx, client, "s3", http.MethodGet, path, nil, nil)
	RGWBackendRequire(t, r, http.StatusOK)
	var state struct{ Status string }
	if err := xml.Unmarshal(r.Body, &state); err != nil || state.Status != status {
		t.Fatalf("%s versioning %q, want %q (%v)", bucket, state.Status, status, err)
	}
}
