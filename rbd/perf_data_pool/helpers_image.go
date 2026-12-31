package perf_data_pool

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// writeProgram writes slowly and without an end, which the rbd command cannot do.
//
//go:embed write_image_until_stopped.py
var writeProgram string

type image struct{ Pool, Name string }

func (i image) String() string { return i.Pool + "/" + i.Name }

func requireDataPool(lab *harness.Lab, i image, pool string) {
	lab.T.Helper()
	info := harness.Decode[struct {
		DataPool string `json:"data_pool"`
	}](lab.T, lab.Exec("rbd", "info", "--format", "json", i.String()))
	if info.DataPool != pool {
		lab.T.Fatalf("condition not established: %s has the data pool %q", i, info.DataPool)
	}
}

// writers run until the test ends. ended gets an error if one of them ends before.
type writers struct{ ended chan error }

// startWriters starts a program for each image that writes 4 KiB about 20 times a second.
func startWriters(lab *harness.Lab, images ...image) writers {
	lab.T.Helper()
	w := writers{ended: make(chan error, len(images))}
	ctx, stop := context.WithCancel(lab.Ctx)
	done := make(chan struct{}, len(images))
	for _, i := range images {
		go func() {
			result, err := lab.Cluster.RunNativeCommand(ctx, lab.Client, ceph.NativeCommand{
				Argv:    []string{"python3", "-c", writeProgram, i.Pool, i.Name},
				Timeout: 15 * time.Minute, MaxStdout: 16 << 10, MaxStderr: 16 << 10, Label: "writer",
			})
			w.ended <- fmt.Errorf("the writer of %s has ended with the exit code %d: %v: %s", i, result.ExitCode, err, result.Stderr)
			done <- struct{}{}
		}()
	}
	lab.T.Cleanup(func() {
		stop()
		for range images {
			<-done
		}
	})
	return w
}

// requireRunning fails the test if a writer has ended.
func (w writers) requireRunning(lab *harness.Lab) {
	lab.T.Helper()
	select {
	case err := <-w.ended:
		lab.T.Fatal(err)
	default:
	}
}
