package swift_formpost_container_crash

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestSwiftFormPostContainer uploads a file with a Swift form to a container, without a
// prefix for the name of the file.
func TestSwiftFormPostContainer(t *testing.T) {
	// Given a container that takes a signed form if its URL ends in a prefix.
	lab := harness.Start(t)
	user := createSwiftUser(lab)
	createContainer(lab, user, container)
	requireAccepted(t, postForm(lab, user, container+"/prefix-", "file"))
	requireListed(t, listContainer(lab, user, container), "prefix-file")

	// When the same form is signed for the container itself and sent to it.
	form := postForm(lab, user, container, "file")
	gateway := readGateway(lab, form.Lost)
	list := listContainer(lab, user, container)

	// Then the gateway uploads the file under its name, or it refuses the form and stores
	// nothing. The defect is reproduced if it crashes instead.
	switch {
	case form.Lost && gateway.segfaulted() && list.Lost:
		lab.Reproduced("the gateway crashed with a segmentation fault and the form got no answer")
	case form.accepted() && gateway.works() && list.has("file"),
		form.refused() && gateway.works() && list.lacks("file"):
		lab.NotReproduced()
	default:
		t.Fatalf("the form neither crashed the gateway nor was accepted or refused: %+v, %+v, the list %+v", form, gateway, list)
	}
}
