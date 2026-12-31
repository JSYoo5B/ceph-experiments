# A user-mode sync pipe replicates what its user may not read

## Defect

A pipe of a bucket sync policy in user mode should replicate only what its user
may read at the source.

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

The source comparison dates the mechanism. The native comparison covers only
the images in [experiment.json](experiment.json).

## Procedure

Use a Linux Docker engine with host networking and room for two single-OSD
clusters. Run from the repository root with exclusive use of the engine.

```sh
./experiment run rgw/sync_user_mode_ignores_read_permission
```

One test uses a bridge network and one the host network. Each builds a fresh
realm with the zones `source` and `destination`, which permits only the flow
from `source` to `destination`.

1. User A has an input bucket and user B an output bucket. The only pipe between
   them acts as B.
2. A writes two objects whose ACLs let B read the ACL. Only one of them also
   lets B read the data. Object ACLs express the permissions because Squid
   ignores the bucket policy here. B's own requests at the source must read both
   ACLs and the readable object and get `403 AccessDenied` for the other.
3. The readable object must replicate, which shows that the pipe works as B. The
   test looks for the denied one at the destination for 35 seconds and again
   after the destination has processed every write.
4. A lets B read the denied object and changes nothing else. It must then
   replicate with the exact content.

Each change of the policy must reach the destination before the next write.

## Result

`REPRODUCED` means that the denied object was at the destination before B could
read it. `NOT_REPRODUCED` means that it appeared only afterwards. Only S3
`NoSuchKey` counts as absence. While waiting for a replica the test retries a
5xx status, a connection error or a timeout. Anything else fails the test.

## Not covered

Bucket policies as the source of the permission, IAM principals, account-owned
buckets and versioned buckets.
