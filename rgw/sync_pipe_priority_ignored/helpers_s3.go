package sync_pipe_priority_ignored

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

// findObjectProgram reads the RADOS objects of a pool, whose names do not tell to which S3
// object they belong.
//
//go:embed find_object_in_pool.py
var findObjectProgram string

// user is an ordinary RGW user with a client for each zone.
type user struct{ atSource, atDestination harness.S3Client }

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
	u := user{client(lab.Realm.Source), client(lab.Realm.Destination)}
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
func createBucket(lab *harness.Lab, u user, bucket, location string) {
	lab.T.Helper()
	body := `<CreateBucketConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><LocationConstraint>` + location + `</LocationConstraint></CreateBucketConfiguration>`
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, u.atSource, "s3", http.MethodPut, "/"+bucket, []byte(body), nil), http.StatusOK)
}

// write writes an object to the input bucket, with the tag "color" unless color is empty.
func (s *bucketSync) write(lab *harness.Lab, object, color string) {
	lab.T.Helper()
	var headers http.Header
	if color != "" {
		headers = http.Header{"X-Amz-Tagging": {"color=" + color}}
	}
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, s.owner.atSource, "s3", http.MethodPut, "/"+input+"/"+object, content(object), headers), http.StatusOK)
}

// replicaClass returns the storage class that the bucket listing gives the replica. The data
// pool of this class must have the content.
func (s *bucketSync) replicaClass(lab *harness.Lab, object string) string {
	lab.T.Helper()
	got, found, err := getObject(lab.Ctx, s.owner.atDestination, "/"+output+"/"+object)
	if err != nil {
		lab.T.Fatal(err)
	}
	if !found {
		lab.T.Logf("%s has no replica", object)
		return noReplica
	}
	if !bytes.Equal(got, content(object)) {
		lab.T.Fatalf("the replica of %s has other content", object)
	}
	r := harness.S3Do(lab.T, lab.Ctx, s.owner.atDestination, "s3", http.MethodGet, "/"+output+"?list-type=2", nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	class, err := listedClass(r.Body, object)
	if err != nil {
		lab.T.Fatal(err)
	}
	pool, ok := dataPools[class]
	if !ok {
		lab.T.Fatalf("the replica of %s has the storage class %q", object, class)
	}
	name := lab.ExecIn(lab.On("destination").Client, "python3", "-c", findObjectProgram, pool, fmt.Sprint(len(got)), fmt.Sprintf("%x", sha256.Sum256(got)))
	lab.T.Logf("the replica of %s has the storage class %s and is the object %s in %s", object, class, name, pool)
	return class
}

// listedClass returns the storage class of the object in a bucket listing.
func listedClass(listing []byte, object string) (string, error) {
	var bucket struct {
		Contents []struct{ Key, StorageClass string } `xml:"Contents"`
	}
	if err := xml.Unmarshal(listing, &bucket); err != nil {
		return "", err
	}
	for _, entry := range bucket.Contents {
		if entry.Key == object {
			return entry.StorageClass, nil
		}
	}
	return "", fmt.Errorf("the bucket listing does not have %s", object)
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
