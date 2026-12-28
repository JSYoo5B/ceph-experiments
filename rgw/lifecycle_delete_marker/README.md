# Lifecycle removal of expired delete markers

## Behavior

An expired object delete marker is eligible for removal when it is the
only version left.

## Procedure

Run `go run ./cmd/experiment run rgw/lifecycle_delete_marker` from the
repository root on a Linux Docker host. TestRGWLifecycleDeleteMarker uses
one OSD, an admin client and a gateway on the selected Tentacle image.

In an enabled bucket the test deletes one absent key and one key with data.
Both keys match the same ExpiredObjectDeleteMarker rule. A separate rule
expires the noncurrent version of a two-version witness after one day.

Background lifecycle threads are disabled. With two seconds per debug day,
the test allows four seconds for the witness to age before invoking
`radosgw-admin lc process` once for the bucket.

## Result

Complete version listings before and after must match the original IDs and
latest flags. Only the lone marker and the older witness version may
disappear. An unchanged witness fails the test because it would leave
processing unproven.

## Not covered

The RADOS layout does not inject a missing head (Ceph Tracker 70853),
construct historical marker encodings or exercise other backends.
