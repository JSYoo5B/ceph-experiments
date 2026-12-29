package empty_copy_source_header_aborts_rgw_test

import "testing"

const assertion = "/usr/include/c++/11/string_view:239: constexpr const _CharT& std::basic_string_view<_CharT, _Traits>::operator[](size_type) const: Assertion '__pos < this->_M_len' failed."

func TestFailedAssertion(t *testing.T) {
	const signal = "\n*** Caught signal (Aborted) **\n in thread ffff thread_name:radosgw\n"
	for log, want := range map[string]string{
		"started\n" + assertion + signal: assertion,
		assertion + signal:               assertion,
		assertion:                        "",
		signal:                           "",
		signal + assertion:               "",
		"":                               "",
	} {
		if got := failedAssertion(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}

func TestJudge(t *testing.T) {
	lost := putReply{Lost: true}
	refused := putReply{Status: 400, Code: "InvalidArgument"}
	aborted, up := gateway{Assertion: assertion}, gateway{Running: true}
	for name, c := range map[string]struct {
		reply                 putReply
		gateway               gateway
		serves                bool
		reproduced, wantError bool
	}{
		"the gateway aborted":           {lost, aborted, false, true, false},
		"the PUT was refused":           {refused, up, true, false, false},
		"only the connection was lost":  {lost, up, true, false, true},
		"another abort":                 {lost, gateway{Assertion: "vector:1: Assertion 'x' failed."}, false, false, true},
		"the gateway stopped otherwise": {lost, gateway{}, false, false, true},
		"an aborted gateway answered":   {refused, aborted, false, false, true},
		"it aborted but still serves":   {lost, aborted, true, false, true},
		"it refused and stopped":        {refused, gateway{}, false, false, true},
		"it no longer serves":           {refused, up, false, false, true},
		"the header was ignored":        {putReply{Status: 200}, up, true, false, true},
		"refused for another reason":    {putReply{Status: 403, Code: "SignatureDoesNotMatch"}, up, true, false, true},
	} {
		symptoms, err := judge(c.reply, c.gateway, c.serves)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
