# Creates without asynchronous directory operations

## Defect

The reply of the MDS to a create has a long form for asynchronous directory operations and
a short one with only an inode number. With `mds_allow_async_dirops` turned off, the MDS
sends the short form. The affected clients expect the long form from every MDS that
supports it (Ceph Tracker 78844). They cannot decode the short one, so that `ceph-fuse`
aborts and all programs on the mount fail.

`Client::verify_reply_trace` in
[v19.2.8 Client.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/client/Client.cc) looks only at the feature of the MDS.
[v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/client/Client.cc) looks at the length of the reply too.

Squid is corrected in 19.2.9. Reef 18.2.8, Tentacle up to 20.2.6 and Umbrella up to 21.2.2
have no correction. Quincy, Reef up to 18.2.7 and Squid up to 19.2.2 have the same code in
the client, but their MDS does not have the option, so nothing triggers it there.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/create_crashes_client_when_async_dirops_disabled
```

One cluster with one OSD and a filesystem, which a container mounts with `ceph-fuse`. The
host must have `/dev/fuse` and allow this container the capability `SYS_ADMIN` and
`apparmor=unconfined`.

1. As the control, a program creates 1000 files with the default value of the option.
2. The test turns `mds_allow_async_dirops` off and requires that the MDS has the new
   value.
3. The trigger is the creation of another 1000 files on the same mount.

## Result

- `REPRODUCED`: a create fails, and `ceph-fuse` has aborted after the exception
  `malformed_input` of `openc_response_t::decode`.
- `NOT_REPRODUCED`: all creates succeed, and `ceph-fuse` is still running.
- Any other combination fails the run.

## Not covered

Programs that use libcephfs directly, and the kernel client.
