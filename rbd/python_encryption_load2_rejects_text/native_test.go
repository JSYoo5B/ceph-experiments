package python_encryption_load2_rejects_text_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const pool = "tc-pool"

//go:embed load.py
var load string

// TestText reports whether encryption_load2 refuses right passphrases because they are text.
func TestText(t *testing.T) {
	// Given an encrypted image and two generations of clones, each with its own passphrase.
	lab := harness.Start(t)

	// When a program opens them with passphrases as bytes and as text.
	o := harness.Decode[observation](t, lab.Python(load, pool))
	t.Logf("%+v", o)
	if o.Load != opened || o.One != opened || o.Bytes != opened || o.LoadWrong != refused || o.Load2Wrong != refused {
		t.Fatal("control not established")
	}

	// Then an affected version refuses the text, and a fixed one opens the clone.
	lab.Report(judge(o))
}
