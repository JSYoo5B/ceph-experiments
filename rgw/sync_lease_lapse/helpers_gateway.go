package sync_lease_lapse

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"strings"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
)

func (z *zones) gateway(zone string) testcontainers.Container {
	return z.lab.Zone(zone).Gateway
}

// pause freezes the gateway container of a zone: every connection stays up, and nothing is
// answered.
func (z *zones) pause(zone string) {
	z.lab.T.Helper()
	// Docker can have frozen the container also if its answer is lost.
	z.paused[zone] = true
	err := exec.CommandContext(z.lab.Ctx, "docker", "pause", z.gateway(zone).GetContainerID()).Run()
	if err := z.settle(z.lab.Ctx, zone, true, err); err != nil {
		z.lab.T.Fatal(err)
	}
}

// resume lets the gateway container of a zone go on. It returns the time right before: the
// gateway runs again no earlier.
func (z *zones) resume(zone string) time.Time {
	z.lab.T.Helper()
	asked := time.Now()
	if err := z.tryResume(z.lab.Ctx, zone); err != nil {
		z.lab.T.Fatal(err)
	}
	return asked
}

// tryResume returns an error unless Docker then reports the container as running and not
// paused, whatever the request returned.
func (z *zones) tryResume(ctx context.Context, zone string) error {
	err := exec.CommandContext(ctx, "docker", "unpause", z.gateway(zone).GetContainerID()).Run()
	return z.settle(ctx, zone, false, err)
}

// settle reads the state of a gateway container after a pause or a resume was requested, and
// records whether the container is still paused. A state that cannot be read leaves the
// record as it is, and the cleanup tries again.
func (z *zones) settle(ctx context.Context, zone string, wantPaused bool, request error) error {
	state, err := z.gateway(zone).State(ctx)
	if err != nil {
		return fmt.Errorf("the gateway container of zone %s: request %v; reading its state: %w", zone, request, err)
	}
	paused, err := checkPaused(zone, wantPaused, containerState{Running: state.Running, Paused: state.Paused, Status: string(state.Status), ExitCode: state.ExitCode})
	if paused {
		z.paused[zone] = true
	} else {
		delete(z.paused, zone)
	}
	if err != nil {
		return fmt.Errorf("%w; the request returned %v", err, request)
	}
	return nil
}

// resumeAll is the cleanup: a paused gateway cannot be stopped in an orderly way.
func (z *zones) resumeAll() {
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Minute)
	defer stop()
	for zone := range z.paused {
		if err := z.tryResume(ctx, zone); err != nil {
			z.lab.T.Error(err)
		}
	}
}

// containerState is what Docker reports of a container.
type containerState struct {
	Running, Paused bool
	Status          string
	ExitCode        int
}

// checkPaused tells whether the gateway container of a zone is paused. The error is nil only
// if it runs in the wanted state. A container that has stopped is not paused, but it does
// not answer again either.
func checkPaused(zone string, want bool, got containerState) (paused bool, err error) {
	switch {
	case !got.Running && !got.Paused:
		return false, fmt.Errorf("condition not established: the gateway container of zone %s is not running (%s, exit code %d)", zone, got.Status, got.ExitCode)
	case got.Paused != want:
		return got.Paused, fmt.Errorf("the gateway container of zone %s is paused=%t (%s), want paused=%t", zone, got.Paused, got.Status, want)
	}
	return got.Paused, nil
}

// setGatewayOption changes an option of the running gateway of a zone, and requires that it
// then has the value.
func (z *zones) setGatewayOption(zone, option, value, want string) {
	z.lab.T.Helper()
	script := fmt.Sprintf(`for s in /var/run/ceph/*.asok; do ceph --admin-daemon "$s" config set %[1]s %[2]s >/dev/null && ceph --admin-daemon "$s" config get %[1]s; done`, option, value)
	code, reader, err := z.gateway(zone).Exec(z.lab.Ctx, []string{"sh", "-c", script}, tcexec.Multiplexed())
	if err != nil {
		z.lab.T.Fatal(err)
	}
	out, err := io.ReadAll(reader)
	if err != nil || code != 0 || !strings.Contains(string(out), want) {
		z.lab.T.Fatalf("%s of the gateway of zone %s: exit code %d, %v: %s", option, zone, code, err, out)
	}
}

// destinationLog returns the log of the gateway of the destination.
func (z *zones) destinationLog() string {
	z.lab.T.Helper()
	reader, err := z.gateway("destination").Logs(z.lab.Ctx)
	if err != nil {
		z.lab.T.Fatal(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		z.lab.T.Fatal(err)
	}
	return string(data)
}

// gatewayPIDs returns the process of the gateway of each zone.
func (z *zones) gatewayPIDs() map[string]int {
	z.lab.T.Helper()
	pids := map[string]int{}
	for _, zone := range z.lab.Realm.Zones() {
		state, err := zone.Gateway.State(z.lab.Ctx)
		if err != nil || !state.Running || state.Paused {
			z.lab.T.Fatalf("gateway of zone %s: %+v, %v", zone.Name, state, err)
		}
		pids[zone.Name] = state.Pid
	}
	return pids
}

// requireSameProcesses requires that no gateway has restarted since the first round.
func (z *zones) requireSameProcesses(r *round) {
	z.lab.T.Helper()
	if now := z.gatewayPIDs(); !maps.Equal(now, z.pids) {
		z.lab.T.Fatalf("round %s: the gateway processes changed from %v to %v", r.Name, z.pids, now)
	}
}

// restartDestination restarts the gateway of the destination, which then reads its stored
// markers again. It returns the time after the start.
func (z *zones) restartDestination() time.Time {
	z.lab.T.Helper()
	gateway := z.lab.Zone("destination").Gateway
	if err := gateway.Stop(z.lab.Ctx, nil); err != nil {
		z.lab.T.Fatalf("stop the gateway of the destination: %v", err)
	}
	if err := gateway.Start(z.lab.Ctx); err != nil {
		z.lab.T.Fatalf("start the gateway of the destination: %v", err)
	}
	restarted := time.Now()
	z.destination = z.lab.S3Client(gateway)
	return restarted
}
