# Filtering RBD image statistics by an EC data pool

## Defect

Ceph Tracker 75480 concerns images with replicated metadata and a separate
erasure-coded data pool. The OSD query selects the data pool, but the manager
extracts the metadata pool ID from the object name. Checking that ID against
the data pool filter discards the counter. The correction matches the data
pool first and resolves the metadata pool for display.

Compare `src/pybind/mgr/rbd_support/perf.py` in v19.2.6 and v19.2.7.
Tentacle v20.2.6 still uses the older check. In Umbrella, v21.2.0 checks
the metadata ID and v21.2.1 corrects the filter to check the data pool ID.
The v14.2.0 implementation in
`src/pybind/mgr/rbd_support/module.py` already checks the extracted ID.
The preceding Mimic release lacks this manager command.

## Procedure

Run `go run ./cmd/experiment run rbd/perf_data_pool` on a Linux Docker
engine with room for three OSDs. The client creates a 2+1 EC pool with OSD
failure domains and overwrites enabled. It checks the data pool with
`rbd info`. Two writers flush 4 KiB writes to separate 8 MiB images.

Each of three consecutive rounds at least six seconds apart requires positive
writes in global iostat for both images and in the replicated pool filter for
its control. For the EC filter the probe reads the manager's successful
`ceph rbd perf image stats` reply directly because iostat retries an empty
first result indefinitely.

## Result

- REPRODUCED requires three empty filtered reports.
- NOT_REPRODUCED requires positive writes to `rbd-meta/striped` in all three
  reports and in `rbd perf image iostat --pool rbd-data`.
- A timeout, failed writer, wrong identity or lack of stable samples fails
  the test. The probe checks a 130-second window between rounds.

## Not covered

The test covers the default namespace and write activity only. It makes no
claim about the accuracy of throughput estimates.
