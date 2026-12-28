package kms_failure_modes_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
)

func TestRGWKMSFailureModes(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Minute)
	defer cancel()
	f := NewRGWExternalKMS(t, ctx, image)
	f.ReadExact(t, f.Trusted, "before revocation")
	t.Run("token-replacement", func(t *testing.T) {
		f.Vault.Call(t, ctx, http.MethodPost, "/v1/auth/token/revoke", map[string]string{"token": f.KMSToken}, http.StatusNoContent)
		// Independent evidence: Vault no longer knows the token.
		f.Vault.Call(t, ctx, http.MethodPost, "/v1/auth/token/lookup", map[string]string{"token": f.KMSToken}, http.StatusBadRequest, http.StatusForbidden)
		revoked := harness.RGWBackendSigned(t, ctx, f.Trusted, "s3", http.MethodGet, f.Bucket+"/encrypted", nil, nil)
		harness.RGWBackendRequire(t, revoked, http.StatusForbidden)
		if harness.RGWBackendErrorCode(revoked.Body) != "AccessDenied" || f.Identity(t, f.Trusted) != f.Object {
			t.Fatal("revoked KMS token did not fail with AccessDenied on the retained object")
		}
		// RGW reads the token file on every Vault request: replacing it at the
		// same path, with the same mode, recovers the running gateway.
		f.KMSToken = f.Vault.Token(t, ctx, "rgw-read-owned")
		if err := f.Gateways[0].CopyToContainer(ctx, []byte(f.KMSToken), RGWKMSTokenFile+".next", 0o600); err != nil {
			t.Fatal("stage replacement token")
		}
		code, _, err := f.Gateways[0].Exec(ctx, []string{"mv", RGWKMSTokenFile + ".next", RGWKMSTokenFile}, tcexec.Multiplexed())
		if err != nil || code != 0 {
			t.Fatalf("replace token file: exit=%d", code)
		}
		f.ReadExact(t, f.Trusted, "replaced token")
		t.Log("revoked token: 403 AccessDenied; same-path replacement recovered the running gateway")
	})

	t.Run("kms-network-cut", func(t *testing.T) {
		cut, err := fault.InterruptNetwork(ctx, f.Cluster, f.Vault.Container, ceph.PublicNetworkPlane)
		if cut != nil {
			t.Cleanup(func() {
				cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
				defer stop()
				if err := cut.Restore(cleanup); err != nil {
					t.Error(err)
				}
			})
		}
		if err != nil {
			t.Fatal(err)
		}
		attached, err := f.Vault.Container.Networks(ctx)
		if err != nil || slices.Contains(attached, bridgeName(t, f.Cluster)) {
			t.Fatalf("Vault is still attached to the cluster bridge: %v %v", attached, err)
		}
		// Only the trusted gateway reaches Vault at all; its request rides the
		// connection that RGW keeps to Vault, which libcurl's low-speed limit
		// aborts. The other gateway shows that KMS-independent requests work.
		started := time.Now()
		failed := harness.RGWBackendSigned(t, ctx, f.Trusted, "s3", http.MethodGet, f.Bucket+"/encrypted", nil, nil)
		harness.RGWBackendRequire(t, failed, http.StatusInternalServerError)
		t.Logf("KMS unreachable: status=%d code=%s after %s", failed.Code, harness.RGWBackendErrorCode(failed.Body), time.Since(started).Round(time.Millisecond))
		for _, client := range f.Clients {
			f.ReadPlain(t, client, "KMS disconnected")
		}
		if err := cut.Restore(ctx); err != nil {
			t.Fatal(err)
		}
		address, err := f.Vault.Container.ContainerIP(ctx)
		if err != nil || address != cut.OriginalAddress.String() {
			t.Fatalf("Vault reattached at %q, want %s: %v", address, cut.OriginalAddress, err)
		}
		// The first requests after reattachment can still fail while RGW opens
		// a new connection; the same object must then read its exact bytes.
		started = time.Now()
		attempts := 0
		RGWBackendWaitStatus(t, ctx, func(callCtx context.Context) harness.RGWBackendResponse {
			attempts++
			return harness.RGWBackendSigned(t, callCtx, f.Trusted, "s3", http.MethodGet, f.Bucket+"/encrypted", nil, nil)
		}, http.StatusOK)
		t.Logf("KMS reconnect: first HTTP 200 after %s, %d attempts", time.Since(started).Round(time.Millisecond), attempts)
		f.ReadExact(t, f.Trusted, "KMS reconnected")
		// Docker publishes the ports again when the endpoint is reattached, so
		// the host port can differ. Vault.Do resolves it on every request.
		f.Vault.Call(t, ctx, http.MethodGet, "/v1/tc/metadata/allowed", nil, http.StatusOK)
		t.Log("KMS reconnect: same address and exact bytes")
	})

	t.Run("sse-s3", func(t *testing.T) {
		deleteBucket := func(name string) {
			t.Helper()
			harness.RGWBackendRequire(t, harness.RGWBackendSigned(t, ctx, f.Trusted, "s3", http.MethodDelete, "/"+name, nil, nil), http.StatusNoContent)
			gone := harness.RGWBackendSigned(t, ctx, f.Trusted, "s3", http.MethodGet, "/"+name+"?list-type=2", nil, nil)
			harness.RGWBackendRequire(t, gone, http.StatusNotFound)
			if harness.RGWBackendErrorCode(gone.Body) != "NoSuchBucket" {
				t.Fatal("deleted SSE-S3 bucket is still visible")
			}
		}
		// The KMS operator removes a key that RGW left behind.
		removeOrphan := func(key string) {
			t.Helper()
			f.Vault.Call(t, ctx, http.MethodPost, "/v1/tctransit/keys/"+key+"/config", map[string]any{"deletion_allowed": true}, http.StatusOK, http.StatusNoContent)
			f.Vault.Call(t, ctx, http.MethodDelete, "/v1/tctransit/keys/"+key, nil, http.StatusNoContent)
			f.Vault.Call(t, ctx, http.MethodGet, "/v1/tctransit/keys/"+key, nil, http.StatusNotFound)
		}

		// Bucket deletion first marks the key deletable, then deletes it.
		// Whether the deletion follows depends on the release: Squid stops
		// after Vault answers the config update with a body, and the key
		// stays. The audit tells the outcomes apart; the key state is read
		// from Vault, never inferred from the S3 response.
		removed := rgwSSES3Bucket(t, ctx, f.Trusted, f.Gateways[0], f.Vault, "tc-sse-s3-removed")
		deleteBucket("tc-sse-s3-removed")
		first := rgwSSES3KeyAudit(t, f.Vault.Audit(t, ctx), "tctransit/keys/"+removed)
		keyState := f.Vault.Do(t, ctx, http.MethodGet, "/v1/tctransit/keys/"+removed, nil)
		retained, err := transitKeyRetained(keyState.Code)
		if err != nil {
			t.Fatal(err)
		}
		if !first.valid(retained, true) {
			t.Fatalf("inconsistent allowed deletion: retained=%t audit=%+v", retained, first)
		}
		if retained {
			requireDeletable(t, keyState.Body)
			experiment.Observe(t, "key after bucket deletion with permission", "retained, no delete sent")
			removeOrphan(removed)
		} else {
			experiment.Observe(t, "key after bucket deletion with permission", "deleted")
		}
		f.Vault.Call(t, ctx, http.MethodGet, "/v1/tctransit/keys/"+RGWSSES3Control, nil, http.StatusOK)

		// A bucket DELETE that RGW reports as successful while Vault refuses the
		// key deletion leaves the key behind. Observe whether RGW retries after permission returns.
		orphan := rgwSSES3Bucket(t, ctx, f.Trusted, f.Gateways[0], f.Vault, "tc-sse-s3-orphan")
		RGWSSES3SetPolicy(t, ctx, f.Vault, false)
		deleteBucket("tc-sse-s3-orphan")
		requireDeletable(t, f.Vault.Call(t, ctx, http.MethodGet, "/v1/tctransit/keys/"+orphan, nil, http.StatusOK))
		f.Vault.Call(t, ctx, http.MethodGet, "/v1/tctransit/keys/"+RGWSSES3Control, nil, http.StatusOK)
		second := rgwSSES3KeyAudit(t, f.Vault.Audit(t, ctx), "tctransit/keys/"+orphan)
		if !second.valid(retained, false) {
			t.Fatalf("refused key deletion: audited config updates=%d deletions=%d refused=%d", second.configured, second.deleted, second.refused)
		}
		RGWSSES3SetPolicy(t, ctx, f.Vault, true)
		// Restoring the permission does not remove the orphan: the bucket it
		// belonged to no longer exists.
		for until := time.Now().Add(5 * time.Second); ; {
			final := !time.Now().Before(until)
			observation := rgwSSES3KeyAudit(t, f.Vault.Audit(t, ctx), "tctransit/keys/"+orphan)
			if observation != second {
				t.Fatal("Transit key audit changed after deletion permission returned")
			}
			requireDeletable(t, f.Vault.Call(t, ctx, http.MethodGet, "/v1/tctransit/keys/"+orphan, nil, http.StatusOK))
			if final {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(min(time.Second, time.Until(until))):
			}
		}
		if second.refused == 0 {
			experiment.Observe(t, "key after bucket deletion without permission", "retained, no delete sent")
		} else {
			experiment.Observe(t, "key after bucket deletion without permission", "retained, delete refused")
		}
		removeOrphan(orphan)
		f.Vault.Call(t, ctx, http.MethodGet, "/v1/tctransit/keys/"+RGWSSES3Control, nil, http.StatusOK)
		t.Logf("SSE-S3 bucket DELETE 204 with key deletion refused=%d: orphan Transit key removed by the KMS operator", second.refused)
	})

	f.Close(t)
}

// rgwSSES3Bucket creates a bucket with default SSE-S3 encryption, writes and
// reads one object without an encryption header, deletes the object and
// returns the bucket's Transit key, which Vault lists beside the control key.
func rgwSSES3Bucket(t *testing.T, ctx context.Context, client harness.S3HTTPClient, gateway *rgw.Gateway, vault *RGWKMSVault, name string) string {
	t.Helper()
	harness.RGWBackendRequire(t, harness.RGWBackendSigned(t, ctx, client, "s3", http.MethodPut, "/"+name, nil, nil), http.StatusOK)
	policy := []byte(`<ServerSideEncryptionConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Rule><ApplyServerSideEncryptionByDefault><SSEAlgorithm>AES256</SSEAlgorithm></ApplyServerSideEncryptionByDefault></Rule></ServerSideEncryptionConfiguration>`)
	harness.RGWBackendRequire(t, harness.RGWBackendSigned(t, ctx, client, "s3", http.MethodPut, "/"+name+"?encryption", policy, nil), http.StatusOK)
	data := bytes.Repeat([]byte("sse-s3-default-encryption\n"), 4096)
	put := harness.RGWBackendSigned(t, ctx, client, "s3", http.MethodPut, "/"+name+"/object", data, nil)
	harness.RGWBackendRequire(t, put, http.StatusOK)
	if put.Headers.Get("X-Amz-Server-Side-Encryption") != "AES256" {
		t.Fatal("bucket default encryption did not select SSE-S3")
	}
	read := harness.RGWBackendSigned(t, ctx, client, "s3", http.MethodGet, "/"+name+"/object", nil, nil)
	harness.RGWBackendRequire(t, read, http.StatusOK)
	if !bytes.Equal(read.Body, data) || read.Headers.Get("X-Amz-Server-Side-Encryption") != "AES256" {
		t.Fatal("SSE-S3 read changed bytes or mode")
	}
	var stats struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(harness.RGWBackendAdmin(t, ctx, gateway, "bucket", "stats", "--bucket", name), &stats) != nil || stats.ID == "" {
		t.Fatal("SSE-S3 bucket native identity unavailable")
	}
	var listed struct {
		Data struct {
			Keys []string `json:"keys"`
		} `json:"data"`
	}
	if json.Unmarshal(vault.Call(t, ctx, "LIST", "/v1/tctransit/keys", nil, http.StatusOK), &listed) != nil {
		t.Fatal("decode Transit key listing")
	}
	// The default key template is the bucket ID.
	want := []string{stats.ID, RGWSSES3Control}
	slices.Sort(want)
	slices.Sort(listed.Data.Keys)
	if !slices.Equal(listed.Data.Keys, want) {
		t.Fatal("expected exactly the bucket ID and the control key")
	}
	harness.RGWBackendRequire(t, harness.RGWBackendSigned(t, ctx, client, "s3", http.MethodDelete, "/"+name+"/object", nil, nil), http.StatusNoContent)
	return stats.ID
}

// rgwSSES3KeyOutcome counts the completed Vault requests on one Transit key
// that bucket deletion makes.
type rgwSSES3KeyOutcome struct{ configured, deleted, refused, attempts int }

func rgwSSES3KeyAudit(t *testing.T, audit []byte, path string) rgwSSES3KeyOutcome {
	t.Helper()
	var outcome rgwSSES3KeyOutcome
	for _, line := range bytes.Split(audit, []byte("\n")) {
		var event struct {
			Type    string `json:"type"`
			Error   string `json:"error"`
			Request struct {
				Path      string `json:"path"`
				Operation string `json:"operation"`
			} `json:"request"`
		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if json.Unmarshal(line, &event) != nil {
			t.Fatal("malformed Transit audit record")
		}
		if event.Type == "request" && event.Request.Path == path && event.Request.Operation == "delete" {
			outcome.attempts++
		}
		if event.Type != "response" {
			continue
		}
		switch {
		case event.Request.Path == path+"/config" && event.Request.Operation == "update" && event.Error == "":
			outcome.configured++
		case event.Request.Path == path && event.Request.Operation == "delete" && event.Error == "":
			outcome.deleted++
		case event.Request.Path == path && event.Request.Operation == "delete" && strings.Contains(event.Error, "permission denied"):
			outcome.refused++
		}
	}
	return outcome
}

// transitKeyRetained distinguishes the key reader's explicit absence response
// from a failed observation, independently of the delete audit.
func transitKeyRetained(status int) (bool, error) {
	switch status {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("Transit key lookup returned HTTP %d", status)
	}
}
func RGWBackendWaitStatus(t *testing.T, parent context.Context, probe func(context.Context) harness.RGWBackendResponse, want int) harness.RGWBackendResponse {
	t.Helper()
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	for {
		if err := ctx.Err(); err != nil {
			t.Fatal(err)
		}
		response := probe(ctx)
		if err := ctx.Err(); err != nil {
			t.Fatal(err)
		}
		if response.Code == want {
			return response
		}
		select {
		case <-ctx.Done():
			harness.RGWBackendRequire(t, response, want)
			return response
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// A gateway that stops after configuration never sends DELETE in either
// policy case. Otherwise each dispatch must have a matching outcome.
func (o rgwSSES3KeyOutcome) valid(stopsAfterConfig, allowed bool) bool {
	if o.configured == 0 || o.attempts != o.deleted+o.refused {
		return false
	}
	if stopsAfterConfig {
		return o.attempts == 0
	}
	if allowed {
		return o.deleted == 1 && o.refused == 0
	}
	return o.deleted == 0 && o.refused > 0
}

func requireDeletable(t *testing.T, body []byte) {
	t.Helper()
	var key struct {
		Data struct {
			Allowed bool `json:"deletion_allowed"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &key) != nil || !key.Data.Allowed {
		t.Fatal("retained key was not marked deletable")
	}
}
