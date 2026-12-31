# Default retention across RGW zones

## Defect

Bucket metadata sync transfers a JSON representation of the bucket instance.
The object lock flag can survive while the default retention rule disappears.
In Nautilus v14.2.5, `src/rgw/rgw_common.h` stores `obj_lock` in the binary
record, but `RGWBucketInfo` in `src/rgw/rgw_json_enc.cc` omits it from JSON.
The preceding v14.2.4 lacks the field. Squid 19.2.5 and Tentacle 20.2.4
are affected. Tentacle 20.2.5 and Umbrella 21.2.0 carry the correction.

## Procedure

Run `./experiment run rgw/multisite_object_lock_sync` from the repository
root. Docker must accommodate two single-OSD clusters at once. The zones
`source`, the metadata master, and `destination` share a realm and a
zonegroup. All components use the selected image.

The source gets a plain bucket and an empty object-lock bucket. Both must
reach the destination, and a canary in the plain bucket must arrive byte for
byte. The source must report versioning enabled and object lock enabled
without a rule. It sets one day of GOVERNANCE retention and reads it back.
After sync readiness and arrival of a bucket that was created later, the
destination has two minutes to return the same rule. If it does, the test
repeats with one year of COMPLIANCE retention and another later bucket.

After the last comparison the source must still have the rule and both zones
must report no lock configuration on the plain bucket. The test also logs
whether the bucket instance JSON on both sides has the rule.

## Result

- `REPRODUCED` means the destination reports no configuration or a different
  configuration after the wait. A missing initial rule ends the comparison.
- `NOT_REPRODUCED` requires both the initial rule and its replacement.
- A failed control, an unreadable final response or an unrelated error
  fails the test.

## Not covered

This checks metadata propagation only. No object is placed under retention
and the test makes no claim about enforcement.
