# Monitors from a long DNS SRV reply

## Defect

A client without monitor addresses in its configuration asks the DNS for the SRV
records of the monitors. The affected versions only read the first 512 bytes of the
reply (Ceph Tracker 68064). Monitors whose records are behind them are not found, and a
client that finds none does not connect.

`DNSResolver::resolve_srv_hosts` in
[v20.2.6 dns_resolve.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/common/dns_resolve.cc)
gives the resolver a buffer of `NS_PACKETSZ`, which is 512 bytes.
[v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/common/dns_resolve.cc) uses
`NS_MAXMSG`, the greatest size of a DNS message.

Quincy, Reef, Squid and Tentacle have no correction. Umbrella has it from 21.2.0.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/dns_srv_reply_over_512_bytes
```

One cluster with three monitors. A small DNS server runs in the client container,
which asks no other one. It has two domains. One names a single monitor, and the
other all three. The name of this domain is so long that already the first record ends
behind 512 bytes. With shorter names a client can connect through the records that fit.
The server truncates a reply of
more than 512 bytes over UDP, so that the resolver asks again over TCP.

1. As a control, `ceph status` must succeed with the domain with one monitor. Its
   configuration has `mon_dns_srv_name` and no address of a monitor.
2. A DNS query from the same container must get all three records of the other
   domain, and the first one must end behind 512 bytes.
3. The trigger is `ceph status` with this domain.

## Result

- `REPRODUCED`: the command failed with the message that it got no monitor from
  the DNS.
- `NOT_REPRODUCED`: the command printed the status of the cluster.
- A failure with another message fails the run.

## Not covered

Daemons that look for the monitors, and replies with addresses of more than 512
bytes.
