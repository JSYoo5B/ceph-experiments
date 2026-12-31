# End of the only session during a create

## Defect

When an MDS answers a request it updates its average load, for which it counts the
sessions. The affected versions leave out sessions that are being killed. If the
only session is killed while one of its requests waits for the journal, the count
is zero and the MDS aborts (Ceph Tracker 70770).

`SessionMap::hit_session` in
[v19.2.8 SessionMap.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/mds/SessionMap.cc)
counts the sessions in some states and asserts that there is one.
[v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/mds/SessionMap.cc) also
counts those in the state `killing`.

Quincy has no correction. Reef is corrected in 18.2.8 and Squid in 19.2.9, and
Tentacle has the correction from 20.2.0. [experiment.json](experiment.json) lists
the comparison set.

## Procedure

```sh
./experiment run cephfs/kill_only_session_during_create
```

Each case has a cluster of its own with one OSD and one filesystem with one MDS, because
the MDS can abort. A program mounts the filesystem and ends the session of this client
with `ceph tell mds session evict`. For a create it pauses the OSDs, so that the journal
of the MDS stands still, and waits until the MDS has the create in its journal queue. The
first create of a session gets no early answer. The program resumes the OSDs when the MDS
shows the session in the state `killing`. The MDS answers the command when the end of the
session is in the journal, behind the create.

1. As controls, the MDS must go on and end the session if the only client is idle, and
   with a create while another client has a session.
2. The trigger is the end of the only session during a create.
3. In each case the test reads the state and the log of the MDS.

## Result

For the trigger the results mean:

- `REPRODUCED`: the MDS ended with the failed assertion `sessions != 0`.
- `NOT_REPRODUCED`: the MDS runs, and the command succeeded, which shows that the MDS
  answered the create.
- An MDS that ended for another reason, and one that runs but did not end the session,
  fail the run.

## Not covered

A session that ends because the client does not answer any more.
