package sync_user_mode_ignores_read_permission

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

const input, output = "tc-sync-mode-input", "tc-sync-mode-output"

// user is an ordinary RGW user with a client for each zone.
type user struct {
	*rgw.User
	atSource, atDestination harness.S3Client
}

func content(object string) []byte {
	return bytes.Repeat([]byte("content of "+object+"\n"), 2048)
}

// createUser creates the user at the source, which is the metadata master, and waits until the
// destination knows it too.
func createUser(lab *harness.Lab, id string) user {
	lab.T.Helper()
	created, err := lab.Realm.Source.CreateUser(lab.Ctx, rgw.UserConfig{ID: id})
	if err != nil {
		lab.T.Fatal(err)
	}
	access, secret, err := created.CreationKey().Credentials()
	if err != nil {
		lab.T.Fatal(err)
	}
	client := func(gateway *rgw.Gateway) harness.S3Client {
		c := lab.S3Client(gateway)
		c.AccessKey, c.SecretKey, c.Region = access, secret, lab.Realm.Source.Region
		return c
	}
	u := user{created, client(lab.Realm.Source), client(lab.Realm.Destination)}
	waitForUser(lab, u)
	return u
}

// waitForUser waits up to two minutes until the destination lists the buckets of the user. It
// refuses the access key until then.
func waitForUser(lab *harness.Lab, u user) {
	lab.T.Helper()
	for deadline := time.Now().Add(2 * time.Minute); ; time.Sleep(time.Second) {
		r := harness.S3Do(lab.T, lab.Ctx, u.atDestination, "s3", http.MethodGet, "/", nil, nil)
		if r.Code == http.StatusOK {
			return
		}
		if time.Now().After(deadline) {
			lab.T.Fatalf("condition not established: the destination does not know the user: status %d, code %q", r.Code, harness.S3ErrorCode(r.Body))
		}
	}
}

// createBucket creates the bucket at the source, which is the metadata master.
func createBucket(lab *harness.Lab, u user, bucket string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, u.atSource, "s3", http.MethodPut, "/"+bucket, nil, nil), http.StatusOK)
}

// readableBy and notReadableBy return object ACLs, because Squid does not evaluate the bucket
// policy of the source for the user of a pipe. With both, the reader may read the ACL, which
// Tentacle and later require before the data. They differ only in the data.
func readableBy(owner, reader user) http.Header {
	acl := notReadableBy(owner, reader)
	acl.Set("X-Amz-Grant-Read", "id="+reader.ID())
	return acl
}

func notReadableBy(owner, reader user) http.Header {
	return http.Header{"X-Amz-Grant-Full-Control": {"id=" + owner.ID()}, "X-Amz-Grant-Read-Acp": {"id=" + reader.ID()}}
}

func writeObject(lab *harness.Lab, u user, object string, acl http.Header) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, u.atSource, "s3", http.MethodPut, "/"+input+"/"+object, content(object), acl), http.StatusOK)
}

// changePermission replaces the ACL and nothing else of the object.
func changePermission(lab *harness.Lab, u user, object string, acl http.Header) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, u.atSource, "s3", http.MethodPut, "/"+input+"/"+object+"?acl", nil, acl), http.StatusOK)
}

// requireRead requires that the user may read the ACL of the object at the source, and gets
// this status for its data.
func requireRead(lab *harness.Lab, u user, object string, status int) {
	lab.T.Helper()
	path := "/" + input + "/" + object
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, u.atSource, "s3", http.MethodGet, path+"?acl", nil, nil), http.StatusOK)
	got := harness.S3Do(lab.T, lab.Ctx, u.atSource, "s3", http.MethodGet, path, nil, nil)
	code := harness.S3ErrorCode(got.Body)
	if got.Code != status || status == http.StatusOK && !bytes.Equal(got.Body, content(object)) || status == http.StatusForbidden && code != "AccessDenied" {
		lab.T.Fatalf("condition not established: reading %s at the source gives the status %d with the code %q, want %d", object, got.Code, code, status)
	}
}

// errUnavailable marks a read without a usable answer: the request failed, timed out or got
// a 5xx status.
var errUnavailable = errors.New("no usable answer")

// getObject returns the object, or false if S3 answers NoSuchKey. Any other answer is an
// error, so it never counts as an absent object.
func getObject(ctx context.Context, c harness.S3Client, path string) ([]byte, bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Endpoint+path, nil)
	if err != nil {
		return nil, false, err
	}
	harness.S3Sign(request, c, nil, time.Now().UTC(), "s3")
	response, err := c.HTTP.Do(request)
	if err != nil {
		return nil, false, fmt.Errorf("%w: GET %s: %w", errUnavailable, path, err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, false, fmt.Errorf("%w: GET %s: %w", errUnavailable, path, err)
	}
	code := harness.S3ErrorCode(body)
	switch {
	case response.StatusCode == http.StatusOK:
		return body, true, nil
	case response.StatusCode == http.StatusNotFound && code == "NoSuchKey":
		return nil, false, nil
	case response.StatusCode >= 500:
		return nil, false, fmt.Errorf("%w: GET %s: status %d, code %q", errUnavailable, path, response.StatusCode, code)
	}
	return nil, false, fmt.Errorf("GET %s: status %d, code %q", path, response.StatusCode, code)
}

// errNoReplica means that the object was absent until the end of the wait.
var errNoReplica = errors.New("the object is absent")

// pollReplica reads the object until it has the content. A gateway that is unavailable for a
// moment does not end the wait, but other content and a refused read do.
func pollReplica(ctx context.Context, bound, interval time.Duration, c harness.S3Client, path string, want []byte) error {
	wait, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	last := errNoReplica
	for {
		got, found, err := getObject(wait, c, path)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case wait.Err() != nil:
			return last
		case errors.Is(err, errUnavailable):
			last = err
		case err != nil:
			return err
		case found && !bytes.Equal(got, want):
			return fmt.Errorf("GET %s: other content", path)
		case found:
			return nil
		default:
			last = errNoReplica
		}
		select {
		case <-wait.Done():
		case <-time.After(interval):
		}
	}
}
