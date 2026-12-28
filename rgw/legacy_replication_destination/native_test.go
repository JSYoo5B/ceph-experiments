package legacy_replication_destination_test

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/xml"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
	"github.com/testcontainers/testcontainers-go"
)

const (
	// writerImage runs the cluster and the gateway that stores the legacy
	// policy, whatever the image under test is.
	writerImage   = "quay.io/ceph/ceph:v19.2.5"
	writerVersion = "ceph version 19.2.5 "

	legacy = "tc-replication-legacy"
	fresh  = "tc-replication-fresh"
	// policy names the destination by its full ARN.
	policy = "<ReplicationConfiguration><Role>arn:aws:iam:::role/replica</Role><Rule><ID>copy</ID><Priority>1</Priority><Filter><Prefix></Prefix></Filter><Status>Enabled</Status><Destination><Bucket>" + arn + "</Bucket></Destination><DeleteMarkerReplication><Status>Disabled</Status></DeleteMarkerReplication></Rule></ReplicationConfiguration>"
)

// TestLegacyReplicationDestination reports whether a gateway doubles the ARN
// prefix of a replication destination that a Squid gateway stored.
func TestLegacyReplicationDestination(t *testing.T) {
	// Given a Squid cluster whose gateway stored a replication policy with the
	// full destination ARN, and a gateway of the image under test beside it,
	// which stored the same policy for another bucket.
	lab := harness.Start(t, harness.ClustersFrom(writerImage))
	allowReplication(lab)
	createVersionedBuckets(lab, legacy, fresh, destination)
	putPolicy(lab, lab.S3, legacy)
	requireStored(lab, lab.Gateway, legacy, arn)
	reader, client := startReader(lab)
	putPolicy(lab, client, fresh)
	requireStored(lab, reader, fresh, storedByReader(lab, reader))

	// When the gateway under test returns both policies.
	freshARN, legacyARN := getDestination(lab, client, fresh), getDestination(lab, client, legacy)
	requireStored(lab, lab.Gateway, legacy, arn)

	// Then an affected gateway adds the prefix to the legacy ARN once more, and
	// a fixed one returns the ARN as it was requested.
	lab.Report(judgeDestinations(freshARN, legacyARN))
}

// allowReplication creates the sync group that bucket policies need and
// restarts the writer, which reads it at start.
func allowReplication(lab *harness.Lab) {
	lab.T.Helper()
	writer := lab.Gateway
	if version := lab.ExecIn(writer, "radosgw", "--version"); !strings.HasPrefix(version, writerVersion) {
		lab.T.Fatalf("legacy writer version: %q", version)
	}
	harness.RGWAdmin(lab.T, lab.Ctx, writer, "sync", "group", "create", "--group-id", "replication-control", "--status", "allowed")
	grace := 3 * time.Second
	if err := writer.Stop(lab.Ctx, &grace); err != nil {
		lab.T.Fatal(err)
	}
	if err := writer.Start(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
	lab.S3 = lab.S3Client(writer)
}

func createVersionedBuckets(lab *harness.Lab, buckets ...string) {
	lab.T.Helper()
	lab.OwnBuckets(buckets...)
	for _, bucket := range buckets {
		harness.RGWSetVersioning(lab.T, lab.Ctx, lab.S3, bucket, "Enabled")
	}
}

// startReader starts the gateway under test on the writer's cluster. Its
// client has the credentials of the writer's user.
func startReader(lab *harness.Lab) (*rgw.Gateway, harness.S3Client) {
	lab.T.Helper()
	reader := lab.StartGateway(rgw.Config{Name: "reader", SkipUserCreation: true}, testcontainers.WithImage(lab.Image))
	client := lab.S3Client(reader)
	client.AccessKey, client.SecretKey, client.Region = lab.S3.AccessKey, lab.S3.SecretKey, lab.S3.Region
	return reader, client
}

func putPolicy(lab *harness.Lab, client harness.S3Client, bucket string) {
	lab.T.Helper()
	sum := md5.Sum([]byte(policy))
	headers := http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(sum[:])}}
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodPut, "/"+bucket+"?replication", []byte(policy), headers), http.StatusOK)
}

// storedByReader is the form in which the reader stores a destination: Squid
// stores the full ARN and later releases the bare bucket name.
func storedByReader(lab *harness.Lab, reader *rgw.Gateway) string {
	lab.T.Helper()
	if strings.HasPrefix(lab.ExecIn(reader, "radosgw", "--version"), "ceph version 19.") {
		return arn
	}
	return destination
}

// requireStored requires that the one enabled copy pipe of bucket is stored
// with the destination want.
func requireStored(lab *harness.Lab, gateway *rgw.Gateway, bucket, want string) {
	lab.T.Helper()
	data := harness.Decode[struct {
		Groups []struct {
			Status string
			Pipes  []struct {
				ID   string
				Dest struct{ Bucket string }
			}
		}
	}](lab.T, string(harness.RGWAdmin(lab.T, lab.Ctx, gateway, "sync", "policy", "get", "--bucket", bucket)))
	var observed []string
	for _, group := range data.Groups {
		if group.Status == "enabled" {
			for _, pipe := range group.Pipes {
				if pipe.ID == "copy" {
					observed = append(observed, pipe.Dest.Bucket)
				}
			}
		}
	}
	if len(observed) != 1 || observed[0] != want {
		lab.T.Fatalf("%s stored destinations %q, want %q", bucket, observed, want)
	}
	lab.T.Logf("%s is stored with the destination %q", bucket, want)
}

// getDestination returns the destination of the one enabled copy rule that a
// GET of the bucket's policy returns.
func getDestination(lab *harness.Lab, client harness.S3Client, bucket string) string {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodGet, "/"+bucket+"?replication", nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	var cfg struct {
		XMLName xml.Name `xml:"ReplicationConfiguration"`
		Rules   []struct {
			ID     string
			Status string
			Bucket string `xml:"Destination>Bucket"`
		} `xml:"Rule"`
	}
	if err := xml.Unmarshal(r.Body, &cfg); err != nil || len(cfg.Rules) != 1 || cfg.Rules[0].ID != "copy" || cfg.Rules[0].Status != "Enabled" {
		lab.T.Fatalf("%s unexpected policy %s: %v", bucket, r.Body, err)
	}
	lab.T.Logf("%s is returned with the destination %q", bucket, cfg.Rules[0].Bucket)
	return cfg.Rules[0].Bucket
}
