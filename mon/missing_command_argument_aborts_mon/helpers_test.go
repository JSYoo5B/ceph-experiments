package missing_command_argument_aborts_mon

import "testing"

func TestCrashReport(t *testing.T) {
	const functions = "(Aborted) **\n 9: (" + missingKey + "(char const*)+0x41)\n 10: (" + lookup + "(...)+0x1)"
	got := crashReport("started\n*** Caught signal " + functions + "\n NOTE: a copy of the executable\n")
	if got != functions {
		t.Errorf("got %q, want %q", got, functions)
	}
	if !(monitor{Crash: got}).abortedOnLookup() || (monitor{Crash: "(Aborted) **\n 9: (" + lookup + "(...)+0x1)"}).abortedOnLookup() {
		t.Error("does not tell a failed lookup from another crash")
	}
	if got := crashReport("started\n"); got != "" {
		t.Errorf("got %q without a crash", got)
	}
}

func TestWithout(t *testing.T) {
	all := map[string]any{"id": 0, "weight": 1.0}
	if got := without(all, "weight"); len(got) != 1 || got["id"] != 0 {
		t.Errorf("got %v", got)
	}
	if len(all) != 2 {
		t.Errorf("the arguments of the control changed to %v", all)
	}
}

func TestRefusedFor(t *testing.T) {
	refused := reply{Answered: true, Code: -22, Message: "invalid pgid ''"}
	if !refused.refusedFor("pgid") || refused.refusedFor("weight") {
		t.Errorf("%+v does not name only its argument", refused)
	}
	if (reply{Code: -110, Message: "pgid"}).refusedFor("pgid") {
		t.Error("a command without an answer counts as refused")
	}
}
