package dot_subvolume_name_marks_parent_directory

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type nameCase struct {
	// command is what follows "ceph fs subvolume". It has the name after the filesystem.
	command []string
	// directory is the one to which the name leads. That of the group for the control.
	directory string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestSubvolumeName runs commands for subvolumes that do not exist, with names that lead to a
// directory above the subvolumes.
func TestSubvolumeName(t *testing.T) {
	for name, c := range map[string]nameCase{
		"an unknown name": {
			command: []string{"info", "tc-fs", "unknown"}, directory: "/volumes/tc-group",
			reproducesOnAffected: false,
		},
		"one dot": {
			command: []string{"info", "tc-fs", "."}, directory: "/volumes/tc-group",
			reproducesOnAffected: true,
		},
		"an empty name": {
			command: []string{"metadata", "set", "tc-fs", "", "key", "value"}, directory: "/volumes/tc-group",
			reproducesOnAffected: true,
		},
		"two dots": {
			command: []string{"info", "tc-fs", ".."}, directory: "/volumes",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testSubvolumeName(t, c) })
	}
}

func testSubvolumeName(t *testing.T, c nameCase) {
	// Given a group with one subvolume. The MDS takes neither the directory of the group nor
	// the one of all groups for a subvolume.
	lab := harness.Start(t)
	lab.Exec("ceph", "fs", "subvolumegroup", "create", "tc-fs", "tc-group")
	lab.Exec("ceph", "fs", "subvolume", "create", "tc-fs", "first", "--group_name", "tc-group")
	requireNoSubvolume(lab, "/volumes", "/volumes/tc-group")

	// When a command gets the name.
	command := subvolumeCommand(lab, append(c.command, "--group_name", "tc-group")...)

	// Then the manager refuses the name, and nothing changes. The defect is reproduced if the
	// directory is a subvolume now. The MDS allows no other one below it.
	marked := isSubvolume(lab, c.directory)
	create := subvolumeCommand(lab, "create", "tc-fs", "second", "--group_name", "tc-group")
	if !c.reproducesOnAffected {
		requireStatus(t, command, noSuchEntry)
		requireStatus(t, create, success)
		requireNoSubvolume(lab, "/volumes", "/volumes/tc-group")
		return
	}
	switch {
	case marked && create == invalid:
		lab.Reproduced("the name makes a subvolume of a parent directory, and no other can be created below it")
	case !marked && command == invalid && create == success:
		lab.NotReproduced()
	default:
		t.Fatalf("the name neither marks the directory nor is refused: exit status %d, marked %t, exit status of the create %d", command, marked, create)
	}
}
