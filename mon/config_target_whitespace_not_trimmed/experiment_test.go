package config_target_whitespace_not_trimmed

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type targetCase struct {
	// target is the name for which the option is set.
	target string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestConfigTarget sets an option for osd.0, with and without spaces behind the name.
func TestConfigTarget(t *testing.T) {
	for name, c := range map[string]targetCase{
		"the name alone": {
			target:               "osd.0",
			reproducesOnAffected: false,
		},
		"two spaces behind the name": {
			target:               "osd.0  ",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testConfigTarget(t, c) })
	}
}

func testConfigTarget(t *testing.T, c targetCase) {
	// Given an OSD with the default of debug_ms, 0/0.
	lab := harness.Start(t)
	waitOption(lab, "debug_ms", "0/0")
	requireNoTargets(t, targetsOf(lab, "debug_ms"))

	// When the option is set for the target, and then removed for the name alone. A second
	// option shows when the OSD has the configuration after the first command.
	lab.Exec("ceph", "config", "set", c.target, "debug_ms", "1/1")
	lab.Exec("ceph", "config", "set", "osd.0", "debug_objclass", "1/1")
	waitOption(lab, "debug_objclass", "1/1")
	value, storedFor := readOption(lab, "debug_ms"), targetsOf(lab, "debug_ms")
	lab.Exec("ceph", "config", "rm", "osd.0", "debug_ms")
	leftFor := targetsOf(lab, "debug_ms")
	t.Logf("the OSD has %s, the option is stored for %q, and after the removal for %q", value, storedFor, leftFor)

	// Then the OSD had the option, and the removal deletes it. The defect is reproduced if
	// the option belongs to the name with the spaces, which no daemon has.
	works := value == "1/1" && slices.Equal(storedFor, []string{"osd.0"}) && len(leftFor) == 0
	if !c.reproducesOnAffected {
		requireWorks(t, works)
		waitOption(lab, "debug_ms", "0/0")
		return
	}
	switch {
	case value == "0/0" && slices.Equal(storedFor, []string{c.target}) && slices.Equal(leftFor, []string{c.target}):
		lab.Reproduced("the option is stored for the name with the spaces, so that the OSD does not get it and the removal does not delete it")
	case works:
		lab.NotReproduced()
	default:
		t.Fatalf("the option belongs neither to the name with the spaces nor to the OSD: value %q, stored for %q, left for %q", value, storedFor, leftFor)
	}
}
