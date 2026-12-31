package acl_change_not_replicated

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestACLChange makes a public object private in one zone and reads it in the other one.
func TestACLChange(t *testing.T) {
	// Given two zones that both return a public object to everybody.
	lab := harness.Start(t)
	first, second := lab.S3Client(lab.Zone("first").Gateway), lab.S3Client(lab.Zone("second").Gateway)
	put(lab, first, bucket, nil)
	waitSynced(lab)
	put(lab, first, bucket+"/object", http.Header{"X-Amz-Acl": {"public-read"}})
	waitPublic(lab, second, bucket+"/object")

	// When the object is made private in the first zone. The second zone has seen this change
	// once it has a public object that was stored later and has caught up.
	put(lab, first, bucket+"/object?acl", http.Header{"X-Amz-Acl": {"private"}})
	put(lab, first, bucket+"/later", http.Header{"X-Amz-Acl": {"public-read"}})
	waitPublic(lab, second, bucket+"/later")
	waitSynced(lab)

	// Then the second zone refuses a GET without credentials, as the first one does. The defect
	// is reproduced if it still returns the object after another minute.
	there := getAnonymously(lab, second, bucket+"/object", http.StatusForbidden, time.Minute)
	here := getAnonymously(lab, first, bucket+"/object", http.StatusForbidden, time.Second)
	requireStatus(t, "a GET without credentials in the first zone", here, http.StatusForbidden)
	requireStatus(t, "a GET of the owner in the second zone", getAsOwner(lab, second, bucket+"/object"), http.StatusOK)
	switch there {
	case http.StatusOK:
		lab.Reproduced("the second zone returns the private object to everybody")
	case http.StatusForbidden:
		lab.NotReproduced()
	default:
		t.Fatalf("the second zone answers a GET without credentials with %d", there)
	}
}
