# Checking the first object copied after an RBD mirror restart

## Defect

The receiver saves a count of contiguous copied objects as
`last_copied_object_number`. When the count is positive, the copy engine
interprets it as the last copied index and adds one. For example, after
objects 0 through 7, the saved count is 8 and the restart can begin at 9,
leaving object 8 stale in a completed replica.

See `src/tools/rbd_mirror/image_replayer/snapshot/Replayer.cc` and
`src/librbd/deep_copy/ImageCopyRequest.cc` at v15.2.0, v19.2.8, v20.2.6
and v21.2.2. The count and index conventions date back to the first
stable snapshot mirroring release, Octopus. Earlier series lack this
mode. No corrected stable patch is known in these three later series.

## Procedure

From the repository root, compare the [selected patches](experiment.json).

```sh
go run ./cmd/experiment run rbd/mirror_resume_checkpoint
```

Use a Linux Docker engine and a Docker CLI pointing at the same engine.
The kernel must support netem rate limiting, prio and u32 on bridges.
The `fault.NetemHelperImage` helper needs NET_ADMIN in the disposable
source OSD's network namespace. It limits only traffic to the forward
receiver to 2 Mbit/s. Two single-OSD clusters, clients and both mirror
receivers use the selected Ceph image. Cleanup restores outstanding
leases and removes all fixture containers and networks.

### Trigger and controls

1. Replicate a 16 MiB image at full speed and verify its exact bytes.
   Rewrite all 64 objects, verify the source and take an ordinary mirror
   snapshot. This avoids the [demotion restart defect](../mirror_demote_restart/).
2. Wait for a checkpoint of at least eight objects whose indexed object
   still holds its previous bytes. Send SIGKILL to the forward receiver.
   With the receiver stopped, require an incomplete copy of that primary
   snapshot, a positive checkpoint inside the image, a fully updated
   prefix and the old checkpoint object.
3. Restore full speed and restart the same receiver. Require the same
   copy to complete. If the interruption missed the window, the replica
   must be exact before trying another snapshot. Three missed attempts
   fail the test.
4. Compare each 256 KiB object with both payloads.

## Result

REPRODUCED means only the checkpoint object retained the old bytes.
NOT_REPRODUCED requires an exact copy followed by planned demotion,
non-forced promotion, role checks and successful reverse replication of a
new write. Short reads, other mismatches and incomplete observations fail
the test.

## Not covered

This checks snapshot copy progress and exported data. It does not test
journal mirroring or recovery after losing an entire cluster.
