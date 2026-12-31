package empty_copy_source_header_aborts_rgw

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
