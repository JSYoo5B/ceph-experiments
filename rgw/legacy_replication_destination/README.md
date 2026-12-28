# Reading a replication destination written by Squid

## Defect

A Squid writer stores a full S3 bucket ARN in a replication pipe. Tentacle
stores the bucket name. A reader that always adds the ARN prefix corrupts
the old value on GET (Ceph Tracker 75770). Tentacle 20.2.2 has this behavior.
The correction in 20.2.3 handles an existing prefix.

## Procedure

Run `go run ./cmd/experiment run rgw/legacy_replication_destination` from
the repository root with Docker available. The single-OSD cluster, admin
client and writer gateway stay on the official 19.2.5 image to keep the
persisted representation and storage backend identical across runs.
Only the second gateway uses the selected image. It also writes a fresh
policy as a control.

The test enables replication through an allowed sync group, restarts the
writer and enables versioning on both source buckets and their destination.
It submits the same rule on each gateway. Admin reads must show one enabled
copy pipe with the full ARN for the old policy both before and after the
reads. The fresh pipe must contain the full ARN on Squid and the bare name
on Tentacle.

## Result

Both GETs must return one enabled copy rule. The fresh destination must
equal the requested ARN. For the old rule, exactly two prefixes mean
`REPRODUCED` and one means `NOT_REPRODUCED`. Any other value or failed
control fails the test.

## Not covered

This checks configuration reads only. It does not upgrade the cluster or
transfer objects.
