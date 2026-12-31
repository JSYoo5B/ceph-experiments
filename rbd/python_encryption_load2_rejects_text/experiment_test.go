package python_encryption_load2_rejects_text

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type passphraseCase struct {
	image string
	// passphrases has the one of the image itself first, and then those of its ancestors.
	passphrases []string
	passedAs    string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestLoad2 opens encrypted images with encryption_load2 of the Python binding.
func TestLoad2(t *testing.T) {
	// Given an encrypted image, a clone of it and a clone of the clone, each with a passphrase
	// of its own. The cases only read them, so they share the cluster.
	lab := harness.Start(t)
	const first, second, third = "tc-passphrase-firstx", "tc-passphrase-second", "tc-passphrase-thirdx"
	createEncryptedImage(lab, "first", first)
	createEncryptedClone(lab, "first", "second", second)
	createEncryptedClone(lab, "second", "third", third)
	requireOpened(t, openImage(lab, "encryption_load", "text", "first", first))
	requireRefused(t, openImage(lab, "encryption_load", "text", "first", "tc-passphrase-wrong"))
	requireRefused(t, openImage(lab, "encryption_load2", "bytes", "first", "tc-passphrase-wrong"))

	for name, c := range map[string]passphraseCase{
		"one passphrase as text": {
			image:                "first",
			passphrases:          []string{first},
			passedAs:             "text",
			reproducesOnAffected: false,
		},
		"three passphrases as bytes": {
			image:                "third",
			passphrases:          []string{third, second, first},
			passedAs:             "bytes",
			reproducesOnAffected: false,
		},
		"three passphrases as text": {
			image:                "third",
			passphrases:          []string{third, second, first},
			passedAs:             "text",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testLoad2(lab.In(t), c) })
	}
}

func testLoad2(lab *harness.Lab, c passphraseCase) {
	// When a program opens the image with the right passphrases.
	got := openImage(lab, "encryption_load2", c.passedAs, c.image, c.passphrases...)

	// Then the image is open and has the data of the first image. The defect is reproduced if
	// the passphrases are refused.
	if !c.reproducesOnAffected {
		requireOpened(lab.T, got)
		return
	}
	switch got {
	case "refused":
		lab.Reproduced("encryption_load2 refuses right passphrases as text")
	case "opened":
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the program did not read the data of the first image: %q", got)
	}
}
