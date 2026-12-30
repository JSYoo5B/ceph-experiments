# Bucket replication into a bucket of another user

## Defect

A user can ask with `PutBucketReplication` that the objects of a bucket are copied into
another bucket. In the affected versions the other zone allows the user to write into
every bucket (Ceph Tracker 69972). Everyone who can create a bucket can so write
into the private bucket of another user.

The zone runs the replication with the permissions of the user who asked for it. In
[v19.2.9 rgw_data_sync.cc](https://github.com/ceph/ceph/blob/v19.2.9/src/rgw/driver/rados/rgw_data_sync.cc)
`RGWUserPermHandler::Init` gives a user without a stored access control list a default
one, which grants this user full control. The check for the write needs a grant in the
list of the bucket or in that of the user. The private bucket refuses the user, and the
default list then allows the write.
[v20.2.0](https://github.com/ceph/ceph/blob/v20.2.0/src/rgw/driver/rados/rgw_data_sync.cc)
no longer makes this default list. It also checks the action `s3:ReplicateObject` and the
policies, which the affected versions do not.

Reef and Squid have no correction, and Tentacle has it from its first release.
[experiment.json](experiment.json) lists the comparison set.

From the source, the defect is as old as the policies for bucket sync, which arrived with
Octopus 15.2.0. Quincy 17.2.8 also has it, but is not in the set. Its second zone looks
the other bucket up without its ID and does not find it.
`RGWSyncGetBucketSyncPolicyHandlerCR` in
[v17.2.8 rgw_data_sync.cc](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_data_sync.cc)
then repeats without an end. No object arrives, also not in a bucket of the same user.

## Procedure

```sh
./experiment run rgw/replication_writes_unowned_bucket
```

Two clusters with one OSD and one gateway each are the zones `first` and `second` of one
zonegroup. A sync group lets buckets ask for a replication and replicates nothing by
itself. The user `tc-a` has two source buckets and a destination, and `tc-b` has a
private bucket.

1. As a control, a direct upload of `tc-a` into the bucket of `tc-b` must fail with
   `AccessDenied`.
2. The trigger is a replication of one source into the bucket of `tc-b`. As the second
   control, the other source is replicated into the destination of `tc-a`.
3. The test stores an object in both sources every ten seconds. The one for `tc-a` must
   arrive in the second zone within five minutes, and the other one gets two minutes
   more.

## Result

- `REPRODUCED`: the object is in the bucket of `tc-b` in the second zone.
- `NOT_REPRODUCED`: this bucket is empty, and that of `tc-a` has the object.
- Any other combination fails the run.

## Not covered

A bucket policy that allows or denies the replication, and accounts.
