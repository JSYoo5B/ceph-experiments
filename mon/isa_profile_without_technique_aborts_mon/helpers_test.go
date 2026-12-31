package isa_profile_without_technique_aborts_mon

import "testing"

func TestCrashReport(t *testing.T) {
	const log = "started\n*** Caught signal (Aborted) **\n 1: (" + createCoder + "(...)+0x1)\n NOTE: a copy of the executable\n"
	if got, want := crashReport(log), "(Aborted) **\n 1: ("+createCoder+"(...)+0x1)"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := crashReport("started\n"); got != "" {
		t.Errorf("got %q without a crash", got)
	}
}

func TestRefusesTechnique(t *testing.T) {
	for stderr, want := range map[string]bool{
		"Error ENOENT: technique=\x01 is not a valid coding technique.": true,
		"UnicodeDecodeError: 'utf-8' codec can't decode byte 0x85":      true,
		"Error EINVAL: the profile has no technique":                    false,
		"": false,
	} {
		if got := refusesTechnique(stderr); got != want {
			t.Errorf("%q: got %t", stderr, got)
		}
	}
}
