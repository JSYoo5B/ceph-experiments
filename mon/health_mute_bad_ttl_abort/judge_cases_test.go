package health_mute_bad_ttl_abort_test

import "testing"

func TestAbortCause(t *testing.T) {
	const thrown = "terminate called after throwing an instance of 'std::invalid_argument'\n  what():  unrecognized unit 'zz'\n"
	const signal = "*** Caught signal (Aborted) **\n in thread ffff thread_name:ms_dispatch\n"
	for log, want := range map[string]string{
		thrown + signal: "std::invalid_argument",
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
	refused := muteReply{Answered: true, ExitCode: 22, Stderr: "Error EINVAL: invalid duration: 1zz (unrecognized unit 'zz')\n"}
	up := func(name string) monitor { return monitor{Name: name, Running: true, Quorum: 3} }
	alone := func(name string) monitor { return monitor{Name: name, Running: true} }
	down := func(name string) monitor { return monitor{Name: name, Abort: "std::invalid_argument"} }
	healthy := []monitor{up("a"), up("b"), up("c")}

	for name, c := range map[string]struct {
		reply      muteReply
		mons       []monitor
		reproduced bool
	}{
		"only the leader aborted":    {muteReply{}, []monitor{down("a"), alone("b"), alone("c")}, true},
		"the next leader aborted":    {muteReply{}, []monitor{down("a"), down("b"), alone("c")}, true},
		"the mute was refused":       {refused, healthy, false},
		"the message has more lines": {muteReply{true, 22, "warning\n" + refused.Stderr}, healthy, false},
	} {
		symptoms, err := judge("a", c.reply, c.mons)
		if err != nil || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}

	for name, c := range map[string]struct {
		reply muteReply
		mons  []monitor
	}{
		"a monitor is missing":         {refused, healthy[:2]},
		"only a peon aborted":          {muteReply{}, []monitor{up("a"), down("b"), up("c")}},
		"an aborted leader answered":   {refused, []monitor{down("a"), alone("b"), alone("c")}},
		"the leader stopped otherwise": {muteReply{}, []monitor{{Name: "a"}, alone("b"), alone("c")}},
		"another exception":            {muteReply{}, []monitor{{Name: "a", Abort: "std::out_of_range"}, alone("b"), alone("c")}},
		"no answer from healthy ones":  {muteReply{}, healthy},
		"the quorum changed":           {refused, []monitor{up("a"), up("b"), {Name: "c", Running: true, Quorum: 2}}},
		"the mute was accepted":        {muteReply{Answered: true}, healthy},
		"refused for another reason":   {muteReply{true, 22, "Error EINVAL: invalid command\n"}, healthy},
	} {
		if symptoms, err := judge("a", c.reply, c.mons); err == nil {
			t.Errorf("%s: want an error, got %q", name, symptoms)
		}
	}
}
