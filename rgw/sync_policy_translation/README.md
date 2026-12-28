# RGW multisite sync policy: pipe priority and user-mode authorization

A bucket sync policy selects objects with pipes. The experiment checks two
promises of a pipe, each with its own buckets in one realm:

- `priority_tags_owner_class`: when several pipes match an object, the one
  with the highest priority decides.
- `ordinary_user_denial_grant`: a pipe in user mode replicates only what its
  user may read at the source.

## Pipe priority

Two pipes share the same endpoints and the prefix `published/`.

| Priority | Tag | Destination class |
| --- | --- | --- |
| 1 | color=blue | STANDARD |
| 7 | color=red or color=blue | STANDARD_IA |

`pipe_rules::find_obj_params` starts one entry before the upper bound of the
object name and stops at that bound. With two equal prefixes it examines only
the last entry for tags and priority. If that entry is the low pipe, red has
no match and blue goes to STANDARD.

The function came with bucket sync policy in
[Octopus v15.2.0](https://github.com/ceph/ceph/blob/v15.2.0/src/rgw/rgw_bucket_sync.cc)
and is the same in
[Squid v19.2.8](https://github.com/ceph/ceph/blob/v19.2.8/src/rgw/driver/rados/rgw_bucket_sync.cc),
[Tentacle v20.2.6](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/driver/rados/rgw_bucket_sync.cc)
and [Umbrella v21.2.2](https://github.com/ceph/ceph/blob/v21.2.2/src/rgw/rgw_bucket_sync.cc).

## User-mode authorization

Up to Squid the destination gateway fetches the object as the zone's system
user and then checks the object and bucket ACLs for the pipe's user, in
`RGWFetchObjFilter_Sync::filter` of
[`rgw_data_sync.cc`](https://github.com/ceph/ceph/blob/v19.2.8/src/rgw/driver/rados/rgw_data_sync.cc).
It refuses an object that these ACLs do not let the user read. It does not
evaluate the source bucket policy.

Tentacle v20.2.0 moved the decision to the source. The destination names the
user in the argument `rgwx-perm-check-uid`, and the source should authorize
the request as that user. `LocalEngine::authenticate` in
[`rgw_rest_s3.cc`](https://github.com/ceph/ceph/blob/v20.2.0/src/rgw/rgw_rest_s3.cc)
reads the argument with `RGWHTTPArgs::get`. Arguments with the prefix `rgwx-`
are kept apart from the others and become visible to `get` only after
authentication has recognized a system request. The argument therefore reads
as empty, and the request keeps the permissions of the system user, which may
read everything. The response also carries `Rgwx-Perm-Checked`, so the
destination skips its own fallback check. v20.2.6 and
[v21.2.2](https://github.com/ceph/ceph/blob/v21.2.2/src/rgw/rgw_rest_s3.cc)
still read the argument this way.

The source comparison dates both mechanisms. The native comparison covers only
the images in [experiment.json](experiment.json).

## Run

Use a Linux Docker engine with host networking and room for two single-OSD
clusters. Run from the repository root with exclusive use of the engine.

```sh
go run ./cmd/experiment run rgw/sync_policy_translation
```

Bridge and host tests each build a fresh two-zone realm from one image.
Both zones have separate pools for the two classes and disable inline data.
The realm permits one-way flow. An enabled bucket group maps an input bucket
of user A to an output bucket of user B and translates ownership to B. Each
policy change must reach the destination before writes.

## Evidence and interpretation

Every defect and network has its own result. Only S3 `NoSuchKey` counts as
absence, and a replica must have the exact source bytes. While polling for a
replica the test retries a 5xx status, a connection error or a timeout. In
the reads that decide a result each of them fails the run.

For `priority_tags_owner_class`:

- Both pipes select blue. Require exact destination bytes as B and a
  forbidden read as A. Only the high pipe selects red. Poll each expected
  replica for up to four minutes, wait for the native bucket checkpoint and
  read again.
- Check each present replica's listed class against its actual pool by
  matching the length and SHA-256 of the S3 bytes in a single RADOS object.
- Probe green, an untagged key, a different prefix, a different source
  bucket and a reverse write for 35 seconds and again after a checkpoint.
- Remove the high pipe. A fresh blue write must use STANDARD. Check the
  remaining pipe's checkpoint and recheck the earlier bytes and classes.

Missing red, a wrong class, an excluded replica, missing fallback or a
changed or lost earlier replica gives `REPRODUCED`. With all controls met
and no symptom the result is `NOT_REPRODUCED`.

For `ordinary_user_denial_grant`, the only pipe runs as B:

- A writes two objects whose ACLs let B read the ACL. Only the second one
  also lets B read the data. Object ACLs express the grants because Squid
  ignores the bucket policy here.
- B's own requests at the source must read both ACLs and the second object
  and get `403 AccessDenied` for the first.
- The second object must replicate, which shows that the pipe works as B.
- Probe the first object at the destination for 35 seconds and again after
  the native bucket checkpoint, which covers its log entry.
- A then grants B the data of the first object and changes nothing else. It
  must now be at the destination.
- Remove the bucket group. Both replicas must keep their exact bytes.

The first object at the destination before the grant gives `REPRODUCED`. Its
absence until the grant gives `NOT_REPRODUCED`.

A failed setup, positive control, owner check, direct read, checkpoint,
payload check, listing or pool proof makes the run fail. The test removes the
bucket groups and discards the realm, gateways and clusters, including on
failure.

This covers unversioned buckets of ordinary users. Bucket policies as the
source of a user-mode grant, IAM principals, account-owned buckets and
versioned buckets are outside scope.
