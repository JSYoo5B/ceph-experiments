package upload_part_copy_bad_source_abort_test

import "testing"

const (
	assertion = "radosgw: src/rgw/rgw_rados.cc:1: void RGWObjectCtx::set_atomic(const rgw_obj&): Assertion `!obj.empty()' failed.\n"
	signal    = "*** Caught signal (Aborted) **\n in thread ffff thread_name:radosgw\n"
)

func TestCrashReport(t *testing.T) {
	for log, want := range map[string]string{
		"started\n" + assertion + signal + " NOTE: a copy\n": assertion + signal,
		assertion:          "",
		signal:             "",
		signal + assertion: "",
		"":                 "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}

func TestJudge(t *testing.T) {
	data := []byte("data")
	lost, ok := reply{Lost: true}, reply{Status: 200, Body: data}
	aborted, up := gateway{Crash: assertion + signal}, gateway{Running: true}
	another := func(line string) gateway { return gateway{Crash: line + "\n" + signal} }
	for name, c := range map[string]struct {
		target                reply
		gateway               gateway
		source                reply
		reproduced, wantError bool
	}{
		"the gateway aborted":           {lost, aborted, lost, true, false},
		"the part was copied":           {ok, up, ok, false, false},
		"only the connection was lost":  {lost, up, ok, false, true},
		"another assertion":             {lost, another("Assertion `x' failed."), lost, false, true},
		"an assertion of the library":   {lost, another("stl_vector.h:1: back(): Assertion '!this->empty()' failed."), lost, false, true},
		"the name only in the trace":    {lost, gateway{Crash: "Assertion `x' failed.\n" + signal + " 1: " + emptyName + "\n"}, lost, false, true},
		"the assertion, another signal": {lost, gateway{Crash: assertion + "*** Caught signal (Segmentation fault) **\n"}, lost, false, true},
		"the gateway stopped otherwise": {lost, gateway{}, lost, false, true},
		"it aborted but still serves":   {lost, aborted, ok, false, true},
		"it no longer serves":           {ok, up, lost, false, true},
		"other bytes":                   {reply{Status: 200, Body: []byte("x")}, up, ok, false, true},
		"the source was not found":      {reply{Status: 404, Code: "NoSuchKey"}, up, ok, false, true},
	} {
		symptoms, err := judge(c.target, data, c.gateway, c.source)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
