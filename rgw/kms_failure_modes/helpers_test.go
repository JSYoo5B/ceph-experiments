package kms_failure_modes

import (
	"strings"
	"testing"
)

func TestTransitRetryAuditDetectsADispatchedDeleteWithoutAReply(t *testing.T) {
	const path = "tctransit/keys/orphan"
	audit := []byte(`{"type":"response","request":{"path":"tctransit/keys/orphan/config","operation":"update"}}`)
	before, err := parseKeyAudit(audit, path)
	if err != nil || before.configured != 1 || before.attempts != 0 {
		t.Fatal("unexpected initial key audit")
	}
	audit = append(audit, []byte("\n"+`{"type":"request","request":{"path":"tctransit/keys/orphan","operation":"delete"}}`)...)
	after, err := parseKeyAudit(audit, path)
	if err != nil || after == before || after.attempts != 1 || after.deleted != 0 {
		t.Fatal("missed the new in-flight deletion")
	}
}

func TestTransitKeyAbsenceRequiresNotFound(t *testing.T) {
	for _, tc := range []struct {
		status          int
		retained, valid bool
	}{
		{200, true, true}, {404, false, true},
		{403, false, false}, {500, false, false}, {204, false, false},
	} {
		retained, err := keyRetained(tc.status)
		if retained != tc.retained || (err == nil) != tc.valid {
			t.Errorf("HTTP %d: retained=%t error=%v", tc.status, retained, err)
		}
	}
}

func TestKeyAuditRefusesAMalformedRecord(t *testing.T) {
	if got, err := parseKeyAudit([]byte(`{"type":"response"`), "tctransit/keys/orphan"); err == nil {
		t.Fatalf("read as %+v", got)
	}
}

func TestFate(t *testing.T) {
	const deleted, refused, notSent, inconsistent = "deleted", "retained, delete refused", "retained, no delete sent", "inconsistent"
	for _, tc := range []struct {
		state keyState
		want  string
	}{
		{keyState{false, keyAudit{configured: 1, attempts: 1, deleted: 1}}, deleted},
		{keyState{true, keyAudit{configured: 1, attempts: 1, refused: 1}}, refused},
		{keyState{true, keyAudit{configured: 1, attempts: 2, refused: 2}}, refused},
		{keyState{true, keyAudit{configured: 1}}, notSent},
		{keyState{}, inconsistent},
		{keyState{true, keyAudit{}}, inconsistent},
		{keyState{false, keyAudit{configured: 1}}, inconsistent},
		{keyState{true, keyAudit{configured: 1, attempts: 1}}, inconsistent},
		{keyState{true, keyAudit{configured: 1, attempts: 1, deleted: 1}}, inconsistent},
		{keyState{false, keyAudit{configured: 1, attempts: 1, refused: 1}}, inconsistent},
		{keyState{false, keyAudit{configured: 1, attempts: 2, deleted: 1}}, inconsistent},
		{keyState{false, keyAudit{attempts: 1, deleted: 1}}, inconsistent},
	} {
		if got := tc.state.fate(); got != tc.want && !(tc.want == inconsistent && strings.HasPrefix(got, inconsistent)) {
			t.Errorf("%+v: %q, want %q", tc.state, got, tc.want)
		}
	}
}
