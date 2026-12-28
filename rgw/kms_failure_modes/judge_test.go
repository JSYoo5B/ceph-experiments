package kms_failure_modes_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// keyDeletion is what Vault shows for the Transit key of a deleted bucket.
type keyDeletion struct {
	// Retained is the state of the key, which is read from Vault and never
	// inferred from the S3 response.
	Retained bool
	Audit    keyAudit
}

// judgeKeys describes what became of the keys of two deleted buckets, one whose
// key RGW may delete and one whose key it may not. Bucket deletion first marks
// the key deletable, then deletes it. Whether the deletion follows depends on
// the release: Squid stops after Vault answers the config update with a body,
// and the key stays. The audit tells the outcomes apart, and both buckets have
// to agree.
func judgeKeys(permitted, denied keyDeletion) (withPermission, withoutPermission string, err error) {
	stops := permitted.Retained
	if !permitted.Audit.valid(stops, true) {
		return "", "", fmt.Errorf("inconsistent allowed deletion: retained=%t audit=%+v", permitted.Retained, permitted.Audit)
	}
	if !denied.Retained || !denied.Audit.valid(stops, false) {
		return "", "", fmt.Errorf("refused key deletion: retained=%t audit=%+v", denied.Retained, denied.Audit)
	}
	withPermission, withoutPermission = "deleted", "retained, delete refused"
	if permitted.Retained {
		withPermission = "retained, no delete sent"
	}
	if denied.Audit.refused == 0 {
		withoutPermission = "retained, no delete sent"
	}
	return withPermission, withoutPermission, nil
}

// keyAudit counts the completed Vault requests on one Transit key
// that bucket deletion makes.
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

// A gateway that stops after configuration never sends DELETE in either
// policy case. Otherwise each dispatch must have a matching outcome.
func (o keyAudit) valid(stopsAfterConfig, allowed bool) bool {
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
