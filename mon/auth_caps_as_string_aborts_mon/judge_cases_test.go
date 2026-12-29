package auth_caps_as_string_aborts_mon_test

import "testing"

func TestAbortCause(t *testing.T) {
	const thrown = "terminate called after throwing an instance of '" + badType + "'\n  what():  bad or missing field 'caps'\n"
	const signal = "*** Caught signal (Aborted) **\n in thread ffff thread_name:ms_dispatch\n"
	for log, want := range map[string]string{
		thrown + signal: badType,
		thrown:          "",
		signal:          "",
		signal + thrown: "",
		"":              "",
	} {
		if got := abortCause(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}

func TestJudge(t *testing.T) {
	refused := addReply{Answered: true, Code: -22, Message: "bad or missing field 'caps'"}
	up := func(name string) monitor { return monitor{Name: name, Running: true, Quorum: 3} }
	alone := func(name string) monitor { return monitor{Name: name, Running: true} }
	down := func(name string) monitor { return monitor{Name: name, Abort: badType} }
	healthy := []monitor{up("a"), up("b"), up("c")}

	for name, c := range map[string]struct {
		reply      addReply
		mons       []monitor
		reproduced bool
	}{
		"two monitors aborted":    {addReply{}, []monitor{down("a"), alone("b"), down("c")}, true},
		"all monitors aborted":    {addReply{}, []monitor{down("a"), down("b"), down("c")}, true},
		"the command was refused": {refused, healthy, false},
	} {
		symptoms, err := judge(c.reply, c.mons)
		if err != nil || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}

	for name, c := range map[string]struct {
		reply addReply
		mons  []monitor
	}{
		"a monitor is missing":        {refused, healthy[:2]},
		"answered after an abort":     {refused, []monitor{down("a"), up("b"), up("c")}},
		"a monitor stopped otherwise": {addReply{}, []monitor{{Name: "a"}, alone("b"), alone("c")}},
		"another exception":           {addReply{}, []monitor{{Name: "a", Abort: "std::out_of_range"}, alone("b"), alone("c")}},
		"no answer from healthy ones": {addReply{}, healthy},
		"the quorum changed":          {refused, []monitor{up("a"), up("b"), {Name: "c", Running: true, Quorum: 2}}},
		"the command was accepted":    {addReply{Answered: true}, healthy},
		"refused for another reason":  {addReply{true, -22, "invalid command"}, healthy},
	} {
		if symptoms, err := judge(c.reply, c.mons); err == nil {
			t.Errorf("%s: want an error, got %q", name, symptoms)
		}
	}
}
