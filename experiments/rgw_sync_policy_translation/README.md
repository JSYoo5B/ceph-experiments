# RGW multisite priority for overlapping tag filters

Two bucket pipes share the same endpoints and the prefix `published/`.
RGW must choose the matching pipe with the highest priority for each key.

| Priority | Tag | Destination class |
| --- | --- | --- |
| 1 | color=blue | STANDARD |
| 7 | color=red or color=blue | STANDARD_IA |

In [Octopus v15.2.0](https://github.com/ceph/ceph/blob/v15.2.0/src/rgw/rgw_bucket_sync.cc)
and [Umbrella v21.2.2](https://github.com/ceph/ceph/blob/v21.2.2/src/rgw/rgw_bucket_sync.cc),
`pipe_rules::find_obj_params` starts one entry before the upper bound of
the object name and stops at that bound. With two equal prefixes it can
check only the last entry for tags and priority. If that entry is the low
pipe, red has no match and blue goes to STANDARD. See also
[Squid v19.2.8](https://github.com/ceph/ceph/blob/v19.2.8/src/rgw/driver/rados/rgw_bucket_sync.cc)
and [Tentacle v20.2.6](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/driver/rados/rgw_bucket_sync.cc).
The source comparison dates the mechanism. The native comparison covers
only the images in [versions.json](versions.json).

## Run

Use a Linux Docker engine with host networking and room for two single-OSD
clusters. Run from the repository root with exclusive use of the engine.

```sh
go run ./cmd/experiment run rgw_sync_policy_translation
```

Bridge and host tests each build a fresh two-zone realm from one image.
Both zones have separate pools for the two classes and disable inline data.
The realm permits one-way flow. The enabled bucket group maps the input
bucket to another owner's output bucket and translates ownership to that
owner. Each policy change must reach the destination before writes.

## Evidence and interpretation

- Both pipes select blue. Require exact destination bytes as the new owner
  and a forbidden read as the original owner. Only the high pipe selects red.
  Poll each expected replica for up to four minutes, wait for the native
  bucket checkpoint and read again. Only S3 NoSuchKey counts as absence.
- Check each present replica's listed class against its actual pool by
  matching the length and SHA-256 of the S3 bytes in a single RADOS object.
- Probe green, an untagged key, a different prefix, a different source
  bucket and a reverse write for 35 seconds and again after a checkpoint.
- Remove the high pipe. A fresh blue write must use STANDARD. Check the
  remaining pipe's checkpoint and recheck the earlier bytes and classes.

Each network reports its own `priority_tags_owner_class` result.
Missing red, a wrong class, an excluded replica, missing fallback or a
changed or lost earlier replica gives `REPRODUCED`. With all controls met
and no symptom the result is `NOT_REPRODUCED`. A failed setup, blue control,
owner check, checkpoint, initial payload check, listing or pool proof makes
the run fail. The test removes the bucket group and discards the realm,
gateways and clusters, including on failure.

This covers unversioned fixture buckets and system-mode pipes. User-mode
authorization, IAM principals and account-owned buckets are outside scope.
