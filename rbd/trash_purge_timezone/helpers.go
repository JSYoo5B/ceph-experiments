package trash_purge_timezone

import (
	_ "embed"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

var (
	// moveProgram uses librbd, because the rbd command takes the end of the protection and
	// not its length.
	//go:embed move_to_trash.py
	moveProgram string
	//go:embed list_trash.py
	listProgram string
	//go:embed purge_trash.py
	purgeProgram string
)

// trashed is an image in the trash. Deadline is the end of its protection in seconds since
// the epoch.
type trashed struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Deadline int64  `json:"deadline"`
}

// moveToTrash creates an image for each delay, moves it to the trash with this delay and
// returns the trash.
func moveToTrash(lab *harness.Lab, pool string, delays ...time.Duration) []trashed {
	lab.T.Helper()
	args := []string{pool}
	for _, delay := range delays {
		name := "due-" + delay.String()
		lab.Exec("rbd", "create", pool+"/"+name, "--size", "1M")
		args = append(args, name, seconds(delay))
	}
	started := now(lab)
	lab.Python(moveProgram, args...)
	moved := now(lab)
	trash := listTrash(lab, pool)
	requireDelays(lab.T, trash, started, moved, delays)
	return trash
}

// requireDelays requires one image for each delay in the trash, whose protection ends within
// two minutes of the delay after its move.
func requireDelays(t *testing.T, trash []trashed, started, moved time.Time, delays []time.Duration) {
	t.Helper()
	if len(trash) != len(delays) {
		t.Fatalf("condition not established: the trash has %v, want %d images", trash, len(delays))
	}
	const tolerance = 2 * time.Minute
	for i, delay := range delays {
		image, end := trash[i], time.Unix(trash[i].Deadline, 0)
		if image.ID == "" || image.Name != "due-"+delay.String() || end.Before(started.Add(delay-tolerance)) || end.After(moved.Add(delay+tolerance)) {
			t.Fatalf("condition not established: %+v is not protected for %s after its move between %s and %s", image, delay, started, moved)
		}
	}
}

// listTrash returns the images in the trash, the one whose protection ends first at the start.
func listTrash(lab *harness.Lab, pool string) []trashed {
	lab.T.Helper()
	trash := harness.Decode[[]trashed](lab.T, runIn(lab, "UTC0", listProgram, pool))
	slices.SortFunc(trash, func(a, b trashed) int { return int(a.Deadline - b.Deadline) })
	lab.T.Logf("trash of %s: %+v", pool, trash)
	return trash
}

// purgeTrash purges the trash from a process in the timezone. It returns the time that this
// process gets if it reads the fields of the cutoff as local time.
func purgeTrash(lab *harness.Lab, pool, timezone string, cutoff time.Time) time.Time {
	lab.T.Helper()
	out := runIn(lab, timezone, purgeProgram, pool, fmt.Sprint(cutoff.Unix()))
	local, err := strconv.ParseInt(out, 10, 64)
	if err != nil {
		lab.T.Fatal(err)
	}
	return time.Unix(local, 0)
}

func runIn(lab *harness.Lab, timezone, program string, args ...string) string {
	lab.T.Helper()
	return lab.Exec(append([]string{"env", "TZ=" + timezone, "python3", "-c", program}, args...)...)
}

// now returns the time on the clock of the client.
func now(lab *harness.Lab) time.Time {
	lab.T.Helper()
	out := lab.Exec("date", "+%s")
	at, err := strconv.ParseInt(out, 10, 64)
	if err != nil {
		lab.T.Fatal(err)
	}
	return time.Unix(at, 0)
}

func seconds(d time.Duration) string { return strconv.FormatInt(int64(d/time.Second), 10) }

// protectedAfter returns the images whose protection ends after this time.
func protectedAfter(trash []trashed, at time.Time) []trashed {
	var kept []trashed
	for _, image := range trash {
		if image.Deadline > at.Unix() {
			kept = append(kept, image)
		}
	}
	return kept
}

// checkEndedBy returns an error if the number of images whose protection has ended at this
// time is another one, or if a protection ends within 30 minutes of it.
func checkEndedBy(trash []trashed, at time.Time, want int) error {
	const margin = 30 * time.Minute
	for _, image := range trash {
		if distance := time.Unix(image.Deadline, 0).Sub(at).Abs(); distance < margin {
			return fmt.Errorf("the protection of %s ends within %s of %s", image.Name, distance, at)
		}
	}
	if ended := len(trash) - len(protectedAfter(trash, at)); ended != want {
		return fmt.Errorf("the protection of %d images has ended at %s, want %d: %v", ended, at, want, trash)
	}
	return nil
}

func requireEndedBy(t *testing.T, trash []trashed, at time.Time, want int) {
	t.Helper()
	if err := checkEndedBy(trash, at, want); err != nil {
		t.Fatalf("condition not established: %v", err)
	}
}

// requireOffset requires that the local reading of the cutoff differs by the offset of the
// timezone.
func requireOffset(t *testing.T, cutoff, asLocalTime time.Time, offset time.Duration) {
	t.Helper()
	if got := cutoff.Sub(asLocalTime); got != offset {
		t.Fatalf("condition not established: the client is %s ahead of UTC, want %s", got, offset)
	}
}

func requireTrash(t *testing.T, got, want []trashed) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("control not established: the trash has %v, want %v", got, want)
	}
}
