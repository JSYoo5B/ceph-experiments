# Authorization of a client for two paths

## Defect

`ceph fs authorize` gives a client access to paths of a filesystem. One command can
name several paths. If the client exists, such a command aborts the leading
monitor of the affected version (Ceph Tracker 64127). The client of the command
then sends it to the next leader, so one command can cost the cluster its quorum.

`MDSAuthCaps::merge` in
[v19.2.0 MDSAuthCaps.cc](https://github.com/ceph/ceph/blob/v19.2.0/src/mds/MDSAuthCaps.cc)
adds the new capabilities to those of the client and asserts that there is only
one. [v19.2.1](https://github.com/ceph/ceph/blob/v19.2.1/src/mds/MDSAuthCaps.cc)
adds each of them.

The update of an existing client came with the defect in Squid 19.2.0, so no
version is from before it. Squid is corrected in 19.2.1.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/fs_authorize_multi_cap_abort
```

One cluster with three monitors, one OSD and two filesystems. Two clients have
access to the first one.

1. As controls, a new client must get two paths of the second filesystem with one
   command, and one of the existing clients must get a single path of it.
2. The trigger is the command with two paths for the other client. It gets 45
   seconds for an answer.
3. The test then reads the state and the log of each monitor container and the
   capabilities of the client.

## Result

- `REPRODUCED`: at least one monitor aborted on the assertion about the number of
  capabilities, and the command got no answer.
- `NOT_REPRODUCED`: the command succeeded, the client has both paths, and all
  monitors run.
- A monitor that ended for another reason and any other result fail the run.

## Not covered

Tentacle and Umbrella, and the addition of `root_squash` to existing capabilities.
The test does not restart the aborted monitors.
