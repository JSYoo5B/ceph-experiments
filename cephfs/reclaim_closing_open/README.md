# Reopening a closing MDS session

## Defect

A restarting service uses a UUID-targeted RESET to take over its previous
instance. Setting the UUID closes the reclaimer's temporary session. If the
client gives up waiting for the close while the MDS is still journaling it,
a mount can reopen the same session. Assigning metadata before checking for
a duplicate lets the MDS find the session itself (Ceph Tracker 66003).
Compare v20.2.2 and v20.2.3 `src/mds/Server.cc`, where the latter defers
the open until the journal is safe. See also `Client::set_uuid` in
`src/client/Client.cc`.

The closing-session check is absent in Squid through 19.2.8 and Tentacle
20.2.2. Tentacle 20.2.3 waits for the close before retrying.

## Procedure

Run `./experiment run cephfs/reclaim_closing_open` on Linux
with Docker. The matching libcephfs C API, MDS debug logs and permission to
pause OSD I/O are necessary. Each case has a disposable cluster of its own
with one MDS, because one of them pauses its OSDs. In the control, a takeover
without a pause must succeed. In the other case the takeover pauses I/O to hold
the close past the client shutdown timeout and attempts the mount while
the session is still closing. The program ends the pause even on failure.

## Result

`REPRODUCED` requires a mount returning `-EPERM` during the pause and
matching duplicate UUID refusals in both logs. `NOT_REPRODUCED` requires
a pending mount, the MDS retrying the open after logging the close and a
successful mount with the expected UUID. Other outcomes fail. The pause
isolates journal delay without simulating a full MDS recovery.
