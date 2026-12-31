package kms_failure_modes

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	sseS3Policy = "rgw-sse-s3-transit"
	// controlKey belongs to nobody in this test and must survive every step.
	controlKey = "unrelated-control"
)

// enableTransit lets RGW create and delete one Transit key per SSE-S3 bucket
// and returns the token for it.
func (vault *kmsVault) enableTransit(lab *harness.Lab) string {
	lab.T.Helper()
	vault.call(lab, http.MethodPost, "/v1/sys/mounts/tctransit", map[string]any{"type": "transit"}, http.StatusNoContent)
	vault.call(lab, http.MethodPost, "/v1/tctransit/keys/"+controlKey, map[string]any{"type": "chacha20-poly1305", "derived": true}, http.StatusOK, http.StatusNoContent)
	vault.permitKeyDeletion(lab, true)
	return vault.createToken(lab, sseS3Policy)
}

// permitKeyDeletion grants RGW the Transit operations of SSE-S3, with or
// without deletion.
func (vault *kmsVault) permitKeyDeletion(lab *harness.Lab, permitted bool) {
	lab.T.Helper()
	capabilities := `"create", "update", "read", "list"`
	if permitted {
		capabilities += `, "delete"`
	}
	vault.call(lab, http.MethodPut, "/v1/sys/policies/acl/"+sseS3Policy, map[string]any{"policy": `path "tctransit/*" { capabilities = [` + capabilities + `] }`}, http.StatusNoContent)
}

// requireOnlyKey requires that Vault has exactly this Transit key and the control key.
func (vault *kmsVault) requireOnlyKey(lab *harness.Lab, key string) {
	lab.T.Helper()
	var listed struct {
		Data struct {
			Keys []string `json:"keys"`
		} `json:"data"`
	}
	if json.Unmarshal(vault.call(lab, "LIST", "/v1/tctransit/keys", nil, http.StatusOK), &listed) != nil {
		lab.T.Fatal("decode Transit key listing")
	}
	want := []string{key, controlKey}
	slices.Sort(want)
	slices.Sort(listed.Data.Keys)
	if !slices.Equal(listed.Data.Keys, want) {
		lab.T.Fatal("condition not established: Vault does not have exactly the key of the bucket and the control key")
	}
}

func (vault *kmsVault) requireControlKey(lab *harness.Lab) {
	lab.T.Helper()
	vault.call(lab, http.MethodGet, "/v1/tctransit/keys/"+controlKey, nil, http.StatusOK)
}

// keyState is what Vault shows for the Transit key of a deleted bucket.
type keyState struct {
	// Retained tells whether the key exists. It is read from Vault and never
	// inferred from the S3 response.
	Retained bool
	Audit    keyAudit
}

// readKey reads the audit and the state of a key. A key that still exists must be marked as
// deletable.
func (vault *kmsVault) readKey(lab *harness.Lab, key string) keyState {
	lab.T.Helper()
	audit, err := parseKeyAudit(vault.auditLog(lab), "tctransit/keys/"+key)
	if err != nil {
		lab.T.Fatal(err)
	}
	found := vault.do(lab, http.MethodGet, "/v1/tctransit/keys/"+key, nil)
	retained, err := keyRetained(found.Code)
	if err != nil {
		lab.T.Fatal(err)
	}
	if retained {
		var key struct {
			Data struct {
				Allowed bool `json:"deletion_allowed"`
			} `json:"data"`
		}
		if json.Unmarshal(found.Body, &key) != nil || !key.Data.Allowed {
			lab.T.Fatal("the retained key is not marked as deletable")
		}
	}
	return keyState{Retained: retained, Audit: audit}
}

// requireUnchanged requires that a retained key and its audit stay as they are.
func (vault *kmsVault) requireUnchanged(lab *harness.Lab, key string, want keyState, during time.Duration) {
	lab.T.Helper()
	for until := time.Now().Add(during); ; {
		final := !time.Now().Before(until)
		if got := vault.readKey(lab, key); !got.Retained || got != want {
			lab.T.Fatalf("the key has changed after the permission to delete it returned: %+v, before %+v", got, want)
		}
		if final {
			return
		}
		select {
		case <-lab.Ctx.Done():
			lab.T.Fatal(lab.Ctx.Err())
		case <-time.After(min(time.Second, time.Until(until))):
		}
	}
}

// removeKey removes a key that RGW left behind, as the KMS operator would.
func (vault *kmsVault) removeKey(lab *harness.Lab, key string) {
	lab.T.Helper()
	path := "/v1/tctransit/keys/" + key
	vault.call(lab, http.MethodPost, path+"/config", map[string]any{"deletion_allowed": true}, http.StatusOK, http.StatusNoContent)
	vault.call(lab, http.MethodDelete, path, nil, http.StatusNoContent)
	vault.call(lab, http.MethodGet, path, nil, http.StatusNotFound)
}

// keyRetained distinguishes the key reader's explicit absence response
// from a failed observation, independently of the delete audit.
func keyRetained(status int) (bool, error) {
	switch status {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("Transit key lookup returned HTTP %d", status)
	}
}

// fate describes what became of the key. Every deletion of a bucket has to mark the key as
// deletable, and every delete request needs an answer. Other states have a description that
// no release gives.
func (k keyState) fate() string {
	a := k.Audit
	marked, answered := a.configured > 0, a.attempts == a.deleted+a.refused
	switch {
	case marked && answered && !k.Retained && a.deleted == 1 && a.refused == 0:
		return "deleted"
	case marked && answered && k.Retained && a.deleted == 0 && a.refused > 0:
		return "retained, delete refused"
	case marked && answered && k.Retained && a.attempts == 0:
		return "retained, no delete sent"
	}
	return fmt.Sprintf("inconsistent: %+v", k)
}

// keyAudit counts the completed Vault requests on one Transit key
// that bucket deletion makes, and all delete requests as attempts.
type keyAudit struct{ configured, deleted, refused, attempts int }

// parseKeyAudit reads the requests on the key at path from a Vault audit log.
func parseKeyAudit(log []byte, path string) (keyAudit, error) {
	var outcome keyAudit
	for _, line := range bytes.Split(log, []byte("\n")) {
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
			return keyAudit{}, errors.New("malformed Transit audit record")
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
	return outcome, nil
}
