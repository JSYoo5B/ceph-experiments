package missing_command_argument_aborts_mon

import "testing"

func TestUncaughtException(t *testing.T) {
	const log = "started\nterminate called after throwing an instance of 'std::out_of_range'\n  what():  map::at\n*** Caught signal (Aborted) **\n"
	if got := uncaughtException(log); got != missingKey {
		t.Errorf("got %q, want %q", got, missingKey)
	}
	if got := uncaughtException("started\n"); got != "" {
		t.Errorf("got %q without an exception", got)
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
