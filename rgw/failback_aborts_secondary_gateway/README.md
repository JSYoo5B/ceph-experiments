# Failback to the first zone

## Defect

The metadata of a realm has one master zone. A new master starts a new period, which
records how far the zone had synced each shard of the log. On the affected versions this
list is empty after `radosgw-admin zone modify --master`, also for a zone that has synced:
the commit of the period reads the sync status of the zone, but the zone already counts as
the master, and the read returns nothing. When another zone becomes the master, the
previous one goes through the periods to sync again. For each period it reads the list of
the next one. The affected versions read an entry of the empty list, and the gateway
aborts (Ceph Tracker 80439). It does so again after every start.

`RGWPeriod::update_sync_status` in
[v20.2.6 rgw_period.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/driver/rados/rgw_period.cc)
makes the list, and `RGWRemoteMetaLog::read_sync_status` and `RGWMetaSyncCR::operate` in
[v20.2.6 rgw_sync.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/driver/rados/rgw_sync.cc)
return nothing for the master and read the list without a look at its size.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/rgw/driver/rados/rgw_sync.cc) skips the
shards without an entry. It also reads the state that the zone has stored
([rgw_period.cc](https://github.com/ceph/ceph/blob/v21.2.1/src/rgw/rgw_period.cc)), so that a
zone that has synced fills the list. A zone without a stored state still makes an empty
one.

Umbrella is corrected in 21.2.1. Tentacle has no correction up to 20.2.6. Quincy 17.2.8,
Reef 18.2.8, Squid 19.2.9 and Tentacle 20.2.0 have the same read, but the experiment
cannot make the empty list there: the commit of the failback fails with `ENOENT`, because
the first zone has no sync state.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/failback_aborts_secondary_gateway
```

Two clusters with one OSD, one gateway and one zone each. The zone `first` is the master.

1. A user that the test creates in `first` must arrive in `second`.
2. As the control, the test commits the period without another master. The gateway of
   `second` must load the new period and go on to sync, which a further user shows. Its
   metadata sync must also have reached the current realm epoch.
3. The gateway of `first` stops, and `second` becomes the master. 20.2.6 asks for
   `--yes-i-really-mean-it`, although `second` has synced, so the test uses the option on
   all versions. The list in this period is empty on 20.2.6 and 21.2.0, and the gateway of
   `second` reads it after the failback. On 21.2.1 it has the state of `second`. The test
   prints the list. A user is created in `second`.
4. The trigger is the failback. `first` pulls the period and becomes the master again with
   `--yes-i-really-mean-it`, because it has not synced. The list in this period must be
   empty too, because 21.2.1 then has to skip it. Then its gateway starts, and a last user
   is created in `first`.

## Result

- `REPRODUCED`: the gateway of `second` aborts at the assertion that an index is less than
  the size of a vector, in the thread of the metadata sync. Its last message is the start
  of the period before the failover, which comes right before the read of the list in the
  period of the failover.
- `NOT_REPRODUCED`: the gateway runs, and the last user arrives in `second`.
- Any other result fails the run.

## Not covered

A second zone that is read-only after the failback, and a failback after `first` has
synced.
