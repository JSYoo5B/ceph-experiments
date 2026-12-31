# The sync pipe with the highest priority does not decide

## Defect

A bucket sync policy selects objects with pipes. When several pipes match an
object, the one with the highest priority should decide.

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

The source comparison dates the mechanism. The native comparison covers only
the images in [experiment.json](experiment.json).

## Procedure

Use a Linux Docker engine with host networking and room for two single-OSD
clusters. Run from the repository root with exclusive use of the engine.

```sh
./experiment run rgw/sync_pipe_priority_ignored
```

One test uses a bridge network and one the host network. Each builds a fresh
realm with the zones `source` and `destination`, which permits only the flow
from `source` to `destination`.

1. Both zones have a placement with a data pool for each storage class. The
   sync group of an input bucket has the two pipes above to an output bucket.
   One user owns both buckets.
2. The user writes a blue and a red object, and three that no pipe selects: a
   green one, one without a tag and a blue one with another prefix. The test
   waits up to four minutes for each expected replica and until the destination
   has processed every write.
3. The pipe with the higher priority is removed and another blue object is
   written.

Each change of the policy must reach the destination before the next write. The
storage class of a replica comes from the bucket listing. The data pool of this
class must have a RADOS object with the content of the replica.

## Result

- `REPRODUCED`: the blue object has the class `STANDARD` and the red one has no
  replica, so the pipe with the lower priority has decided.
- `NOT_REPRODUCED`: both have the class `STANDARD_IA`.

As the controls, the objects that no pipe selects must have no replica for 35
seconds and after the destination has processed every write, and the last blue
object must have the class `STANDARD`. Only S3 `NoSuchKey` counts as absence.
Anything else fails the test.
