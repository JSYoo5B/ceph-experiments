# Restarting an RBD mirror receiver during demotion

## Defect

A planned failover needs the receiver to finish copying the demotion
snapshot. In Squid 19.2.3 and Tentacle 20.2.0, the receiver treats an
incomplete non-primary demotion snapshot as orphaned on restart. Squid
19.2.4 and Tentacle 20.2.1 check completion before assigning that state
(Ceph Tracker 73528). See `src/librbd/mirror/GetInfoRequest.cc` at those
tags. The original branch already exists in v15.2.0, the first stable
release with snapshot mirroring, so there is no earlier comparison.

## Procedure

From the repository root, run the [version matrix](experiment.json) with

```sh
go run ./cmd/experiment run rbd/mirror_demote_restart
```

Use a Linux Docker engine with bridge networks, kernel netem, prio and
u32 support, and a Docker CLI targeting that engine. Allow NET_ADMIN for
the helper selected by `fault.NetemHelperImage`. Each run creates two
disposable single-OSD clusters, clients and snapshot receivers in both
directions from the selected Ceph image. Only packets from the source OSD
to the forward receiver are limited to 2 Mbit/s. The helper works inside
the OSD network namespace. Cleanup restores the lease on failure and
removes the links, clients and clusters.

### Trigger and controls

Verify both 16 MiB images on the destination, rewrite every object and
demote both primaries without an intervening snapshot. Check the source
bytes and require incomplete demotion copies immediately before and after
sending SIGKILL to the forward receiver. While it is down, export the
surviving replica and force-disable and remove the other source image.
Restore the link speed and restart the same container.

## Result

- **demotion-resume** is REPRODUCED if the same copy stays incomplete or
  the removed image's replica remains listed. Each check allows five
  minutes and needs a fresh successful observation at expiry.
  NOT_REPRODUCED requires completion and removal. A changed snapshot
  identity, unavailable observation or stopped receiver fails the test.
- **resumed-bytes** requires completion, a positive in-range checkpoint,
  a new prefix and the previous bytes at the checkpoint when stopped.
  Without this evidence the test omits this result, so the manifest
  requires only demotion-resume. Allow four minutes for an exact export
  (NOT_REPRODUCED). Only a stale checkpoint object with every other
  object correct counts as REPRODUCED. Other mismatches fail the test.

When both checks give NOT_REPRODUCED, require non-forced promotion,
verify the roles and replicate a new write back. The demotion fix alone
does not establish byte integrity. The [ordinary snapshot experiment](../mirror_resume_checkpoint/)
isolates the checkpoint behavior without demotion.
