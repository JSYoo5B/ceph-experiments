# Session of a reporting daemon with the manager

## Defect

A daemon sends its statistics to the manager every five seconds by default. It closes a
connection on which it received nothing for `ms_connection_idle_timeout`, 15 minutes by
default. The manager does not answer the reports. The affected versions therefore close
the session in use and open another, which has to start with the descriptions of all
counters again (Ceph Tracker 81784).

`AsyncConnection::tick` in
[v20.2.6 AsyncConnection.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/msg/async/AsyncConnection.cc) looks only at received data.
[v21.2.1 MgrClient.cc](https://github.com/ceph/ceph/blob/v21.2.1/src/mgr/MgrClient.cc) sends a keepalive with a report once half of the timeout has passed, and the manager answers it.

Umbrella is corrected in 21.2.1. The older series have no correction up to Quincy 17.2.8,
Reef 18.2.8, Squid 19.2.9 and Tentacle 20.2.6.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mgr/session_dropped_on_idle_timeout
```

One cluster with three OSDs, which log their reports. Both cases share it, because each
watches an OSD of its own. `osd.0` gets a timeout of 60 seconds. `osd.1` is the control and
gets 900 seconds, which is the default. Both start again, one after the other, because the
option holds for new connections.

The trigger is time: both send reports for the same five minutes, one per second, because
ceph-testcontainers-go sets `mgr_stats_period` to 1. The test counts the reports, the
connections to the manager that were closed as idle, and the new sessions in the logs of
both OSDs. Each must send at least 50 reports, and the manager must stay the same.

## Result

- `REPRODUCED`: `osd.0` closed its connection as idle at least twice, and started a new
  session each time.
- `NOT_REPRODUCED`: `osd.0` kept its session.
- A closed session of `osd.1` and any other combination fail the run.

## Not covered

The default timeout, and the load on the manager when many daemons connect again at once.
