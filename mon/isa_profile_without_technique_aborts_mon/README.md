# Profile for the ISA plugin without a technique

## Defect

A client can create an erasure code profile for the plugin `isa` without the technique and
the number of coding chunks `m`. The monitors complete such a profile from the default profile
only if this one has the same plugin. With another default plugin the affected versions read
the missing values from other content of the memory (Ceph Tracker 81426). What happens depends
on this content:

- The leader of the monitors aborts. The client then sends the command to the next leader, which
  aborts too. The cluster has no quorum any more until an administrator starts the monitors
  again.
- The monitor refuses the content as a wrong technique. The answer can have bytes that are not
  text, and the `ceph` command then ends with a `UnicodeDecodeError`.

`ErasureCodePluginIsa::factory` in
[v21.2.2 ErasureCodePluginIsa.cc](https://github.com/ceph/ceph/blob/v21.2.2/src/erasure-code/isa/ErasureCodePluginIsa.cc)
reads both values without a check that the profile has them. In
[v20.2.6](https://github.com/ceph/ceph/blob/v20.2.6/src/erasure-code/isa/ErasureCodePluginIsa.cc)
it uses a default technique.

The defect arrived with Umbrella 21.2.0. All its releases have it, and none has a correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/isa_profile_without_technique_aborts_mon
```

One cluster with three monitors. The test creates profiles for the plugin `isa` with
`ceph osd erasure-code-profile set`.

1. As the first control, a profile has `k=4` only. The default profile still has the plugin
   `isa`, as it does from Tentacle on.
2. The default profile (`osd_pool_default_erasure_code_profile`) gets the plugin `jerasure`.
3. As the second control, a profile has `k=4`, `m=2` and `technique=reed_sol_van`.
4. The trigger is again a profile with `k=4` only.

## Result

- `REPRODUCED`: at least one monitor ends with a crash in `ErasureCodePluginIsa::factory`, and
  the command has no answer after 45 seconds. Or all monitors run, and the answer refuses a
  technique.
- `NOT_REPRODUCED`: all monitors run, and the command has another answer. This can be an error
  about the missing values.

A monitor that ends for another reason fails the run.

## Not covered

The return of the monitors after the abort.
