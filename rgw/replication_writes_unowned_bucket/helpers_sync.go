package replication_writes_unowned_bucket

import (
	"crypto/md5"
	"encoding/base64"
	"net/http"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
)

// allowReplication lets buckets ask for a replication into the second zone, which then does
// not replicate the other buckets.
func allowReplication(lab *harness.Lab) {
	lab.T.Helper()
	group, err := lab.Realm.CreateSyncGroup(lab.Ctx, multisite.SyncPolicyScope{}, multisite.SyncGroupConfig{ID: "tc-allowed", Status: multisite.SyncAllowed})
	if err != nil {
		lab.T.Fatal(err)
	}
	if err := group.CreateFlow(lab.Ctx, multisite.SyncFlowConfig{SourceZone: "first", DestinationZone: "second"}); err != nil {
		lab.T.Fatal(err)
	}
	if err := group.CreatePipe(lab.Ctx, multisite.SyncPipeConfig{ID: "all", SourceZones: []string{"first"}, DestinationZones: []string{"second"}}); err != nil {
		lab.T.Fatal(err)
	}
	// This also restarts the gateways, which then know the group.
	if err := group.Apply(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
	waitForSync(lab)
}

func waitForSync(lab *harness.Lab) {
	lab.T.Helper()
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "second", "first"); err != nil {
		lab.T.Fatalf("condition not established: the second zone does not sync: %v", err)
	}
}

// replicate asks for the replication of a bucket into another one. Releases up to Squid take
// the name of the destination and later ones only its ARN.
func replicate(lab *harness.Lab, client harness.S3Client, source, destination string) {
	lab.T.Helper()
	var r harness.S3Response
	for _, name := range []string{destination, "arn:aws:s3:::" + destination} {
		body := []byte("<ReplicationConfiguration><Role>arn:aws:iam:::role/replica</Role><Rule><ID>copy</ID><Priority>1</Priority><Filter><Prefix></Prefix></Filter><Status>Enabled</Status><Destination><Bucket>" + name + "</Bucket></Destination><DeleteMarkerReplication><Status>Disabled</Status></DeleteMarkerReplication></Rule></ReplicationConfiguration>")
		sum := md5.Sum(body)
		headers := http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(sum[:])}}
		r = harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodPut, "/"+source+"?replication", body, headers)
		if r.Code == http.StatusOK {
			lab.T.Logf("%s is replicated into %s", source, name)
			return
		}
	}
	harness.S3Require(lab.T, r, http.StatusOK)
}
