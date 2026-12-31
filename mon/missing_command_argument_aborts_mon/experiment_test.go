package missing_command_argument_aborts_mon

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type commandCase struct {
	// client sends the command. The reader can only read from the monitors.
	client, prefix string
	// arguments are the required ones. A nil value stands for a placement group.
	arguments map[string]any
	// missing is the one that the trigger leaves out.
	missing string
}

// TestSend sends commands without a required argument. Each case is a defect of its own.
func TestSend(t *testing.T) {
	for defect, c := range map[string]commandCase{
		"pg-map": {
			client: reader, prefix: "pg map",
			arguments: map[string]any{"pgid": nil}, missing: "pgid",
		},
		"setmaxosd": {
			client: admin, prefix: "osd setmaxosd",
			arguments: map[string]any{"newmax": 10}, missing: "newmax",
		},
		"set-full-ratio": {
			client: admin, prefix: "osd set-full-ratio",
			arguments: map[string]any{"ratio": 0.95}, missing: "ratio",
		},
		"reweight": {
			client: admin, prefix: "osd reweight",
			// JSON has 1.0 as the integer 1, which the monitor refuses for a real number.
			arguments: map[string]any{"id": 0, "weight": 0.5}, missing: "weight",
		},
	} {
		t.Run(defect, func(t *testing.T) { testSend(t, defect, c) })
	}
}

func testSend(t *testing.T, defect string, c commandCase) {
	// Given three monitors, which accept the command with all arguments. This is the control.
	lab := harness.Start(t)
	createReader(lab)
	if c.missing == "pgid" {
		c.arguments = map[string]any{"pgid": createPG(lab)}
	}
	if got := send(lab, c.client, c.prefix, c.arguments); !got.succeeded() {
		t.Fatalf("control not established: the complete command has the result %+v", got)
	}

	// When the client sends it without one of them.
	got := send(lab, c.client, c.prefix, without(c.arguments, c.missing))

	// Then the monitor refuses the command and names the argument. The defect is reproduced if
	// the monitor aborts, because it reads the argument for the text of this error. The command
	// then gets no answer, because the client also sends it to the next monitor.
	switch aborted := countAborted(readMonitors(lab)); {
	case aborted > 0 && !got.Answered:
		lab.Defect(defect).Reproduced("monitors aborted and the command got no answer")
	case aborted == 0 && got.refusedFor(c.missing):
		lab.Defect(defect).NotReproduced()
	default:
		t.Fatalf("%d monitors aborted, but the command has the result %+v", aborted, got)
	}
}
