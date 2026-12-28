package kms_failure_modes_test

import "testing"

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
		retained, err := transitKeyRetained(tc.status)
		if retained != tc.retained || (err == nil) != tc.valid {
			t.Errorf("HTTP %d: retained=%t error=%v", tc.status, retained, err)
		}
	}
}

func TestTransitDeletionEvidence(t *testing.T) {
	for _, tc := range []struct {
		audit                 keyAudit
		stops, allowed, valid bool
	}{
		{keyAudit{configured: 1}, true, true, true},
		{keyAudit{configured: 1}, true, false, true},
		{keyAudit{configured: 1, attempts: 1, deleted: 1}, false, true, true},
		{keyAudit{configured: 1, attempts: 1, refused: 1}, false, false, true},
		{keyAudit{}, true, true, false},
		{keyAudit{configured: 1, attempts: 1}, true, true, false},
		{keyAudit{configured: 1, attempts: 1, deleted: 1}, true, true, false},
		{keyAudit{configured: 1, attempts: 1, refused: 1}, false, true, false},
		{keyAudit{configured: 1}, false, false, false},
		{keyAudit{configured: 1, attempts: 1, deleted: 1}, false, false, false},
	} {
		if tc.audit.valid(tc.stops, tc.allowed) != tc.valid {
			t.Errorf("unexpected verdict for %+v", tc)
		}
	}
}

func TestKeyAuditRefusesAMalformedRecord(t *testing.T) {
	if got, err := parseKeyAudit([]byte(`{"type":"response"`), "tctransit/keys/orphan"); err == nil {
		t.Fatalf("read as %+v", got)
	}
}

func TestJudgeKeys(t *testing.T) {
	stopped := keyDeletion{Retained: true, Audit: keyAudit{configured: 1}}
	deleted := keyDeletion{Audit: keyAudit{configured: 1, attempts: 1, deleted: 1}}
	refused := keyDeletion{Retained: true, Audit: keyAudit{configured: 1, attempts: 1, refused: 1}}
	for name, tc := range map[string]struct {
		permitted, denied keyDeletion
		with, without     string
		valid             bool
	}{
		"no delete sent":                   {stopped, stopped, "retained, no delete sent", "retained, no delete sent", true},
		"deleted and refused":              {deleted, refused, "deleted", "retained, delete refused", true},
		"stops only with permission":       {permitted: stopped, denied: refused},
		"stops only without permission":    {permitted: deleted, denied: stopped},
		"refused with permission":          {permitted: refused, denied: refused},
		"deleted without permission":       {permitted: deleted, denied: deleted},
		"gone although the delete refused": {permitted: deleted, denied: keyDeletion{Audit: refused.Audit}},
		"no audit":                         {},
	} {
		with, without, err := judgeKeys(tc.permitted, tc.denied)
		if (err == nil) != tc.valid || with != tc.with || without != tc.without {
			t.Errorf("%s: %q, %q, %v", name, with, without, err)
		}
	}
}
