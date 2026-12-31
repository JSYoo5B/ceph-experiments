# Experiments

The Experiment workflow writes this file. Do not edit it. Search it for a
tracker number, a Ceph version or a word of the subject. A version that is not
listed has no known status. It is unknown, not unaffected. For such a version
"./experiment list -version VERSION" shows the closest listed ones.

"Data" says how many of the listed versions gave the expected result in
results.jsonl, and names the others. "By earlier code" counts the versions that
have not run again since the code of the experiment changed.

## Defects

### Defects: cephfs

| Experiment | Subject | Ceph Tracker | Affected | Not affected | Data |
| --- | --- | --- | --- | --- | --- |
| [`cephfs/caps_apply_to_every_filesystem`](cephfs/caps_apply_to_every_filesystem/) | MDS caps for one filesystem apply to every filesystem | 72167 | 19.2.2 19.2.3 19.2.4 | 19.2.5 20.2.4 | 5 of 5 as expected, 5 by earlier code |
| [`cephfs/client_evict_without_filter_evicts_all`](cephfs/client_evict_without_filter_evicts_all/) | Eviction of CephFS clients without a filter | 58619 | 17.2.7 18.2.4 19.2.0 | 17.2.8 18.2.5 19.2.1 | 6 of 6 as expected |
| [`cephfs/create_crashes_client_when_async_dirops_disabled`](cephfs/create_crashes_client_when_async_dirops_disabled/) | Creates without asynchronous directory operations | 78844 | 18.2.8 19.2.8 20.2.6 21.2.2 | 19.2.9 | 5 of 5 as expected, 5 by earlier code |
| [`cephfs/dangling_symlink_create`](cephfs/dangling_symlink_create/) | libcephfs creates through a dangling symlink at the new name | 82376 | 19.2.3 19.2.8 20.2.0 20.2.6 21.2.0 21.2.2 | 19.2.2 | 7 of 7 as expected |
| [`cephfs/dashboard_evict_one_client_evicts_all`](cephfs/dashboard_evict_one_client_evicts_all/) | Eviction of one client in the Dashboard | 59418 | 17.2.6 | 17.2.7 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`cephfs/data_pool_of_two_filesystems_mixes_files`](cephfs/data_pool_of_two_filesystems_mixes_files/) | Data pool of one filesystem added to another one | 54111 | 17.2.8 | 18.2.0 19.2.0 | 3 of 3 as expected |
| [`cephfs/deep_tree_subvolume_purge_stuck`](cephfs/deep_tree_subvolume_purge_stuck/) | Removal of a subvolume with a deep directory tree | 71648 | 17.2.8 18.2.8 19.2.9 20.2.2 | 20.2.3 21.2.0 | 6 of 6 as expected |
| [`cephfs/empty_path_statxat_chownat_aborts_client`](cephfs/empty_path_statxat_chownat_aborts_client/) | Calls of libcephfs with an empty path | 68189 | 17.2.8 18.2.7 19.2.2 | 18.2.8 19.2.3 20.2.0 | 6 of 6 as expected |
| [`cephfs/flock_upgrade_then_unlock_leaves_held_lock`](cephfs/flock_upgrade_then_unlock_leaves_held_lock/) | Unlock during the upgrade of a flock | 79952 | 17.2.8 18.2.8 19.2.8 20.2.6 21.2.2 | 19.2.9 | 6 of 6 as expected, 6 by earlier code |
| [`cephfs/fs_down_with_ephemeral_pins_aborts_mds`](cephfs/fs_down_with_ephemeral_pins_aborts_mds/) | CephFS shutdown with ephemeral pins | 76059 | 17.2.8 18.2.8 19.2.8 20.2.2 | 19.2.9 20.2.3 21.2.0 | 7 of 7 as expected |
| [`cephfs/fsync_hangs_under_write_delegation`](cephfs/fsync_hangs_under_write_delegation/) | fsync under a write delegation | 73298 | 17.2.8 18.2.8 19.2.8 20.2.1 | 19.2.9 20.2.2 | 6 of 6 as expected, 6 by earlier code |
| [`cephfs/kill_only_session_during_create`](cephfs/kill_only_session_during_create/) | End of the only session during a create | 70770 | 17.2.8 18.2.7 19.2.8 | 18.2.8 19.2.9 20.2.0 | 6 of 6 as expected |
| [`cephfs/mds_requests_json`](cephfs/mds_requests_json/) | Concurrent lock requests in the client admin socket | 73639 | 19.2.6 20.2.0 | 19.2.7 20.2.1 | 4 of 4 as expected, 4 by earlier code |
| [`cephfs/mirror_blockdiff_empty_versions`](cephfs/mirror_blockdiff_empty_versions/) | CephFS mirror blockdiff across two empty object versions aborts the MDS | 82726 | 19.2.3 19.2.8 | 20.2.0 20.2.6 21.2.0 21.2.2 | 6 of 6 as expected |
| [`cephfs/mirror_daemon_redistribution`](cephfs/mirror_daemon_redistribution/) | CephFS mirror directory redistribution when a daemon joins | 79010 | 16.2.7 19.2.8 20.2.6 21.2.2 | 16.2.6 | 5 of 5 as expected |
| [`cephfs/pool_mksnap_on_fs_pool_breaks_snapshots`](cephfs/pool_mksnap_on_fs_pool_breaks_snapshots/) | CephFS snapshots after a snapshot of the data pool | 59552 | 17.2.6 | 17.2.7 18.2.0 | 3 of 3 as expected |
| [`cephfs/rank0_damaged_after_interrupted_stop`](cephfs/rank0_damaged_after_interrupted_stop/) | Crash at the end of fs down | 72983 | 19.2.6 20.2.0 | 19.2.7 20.2.1 | 4 of 4 as expected, 4 by earlier code |
| [`cephfs/readdir_after_snapdiff`](cephfs/readdir_after_snapdiff/) | Listing the same snapshot after snapdiff | 82534 | 18.2.1 19.2.8 20.2.6 21.2.2 |  | 4 of 4 as expected |
| [`cephfs/readdir_skips_name_at_fragment_boundary`](cephfs/readdir_skips_name_at_fragment_boundary/) | Listing of a split directory | 79517 | 17.2.8 18.2.8 19.2.8 20.2.6 21.2.2 | 19.2.9 | 6 of 6 as expected |
| [`cephfs/reclaim_closing_open`](cephfs/reclaim_closing_open/) | Reopening a closing MDS session | 66003 | 19.2.7 19.2.8 20.2.2 | 20.2.3 | 4 of 4 as expected |
| [`cephfs/rename_over_linked_files_aborts_other_rank`](cephfs/rename_over_linked_files_aborts_other_rank/) | Two renames over names of one file with two MDS ranks | 81730 | 17.2.8 18.2.8 19.2.9 20.2.6 21.2.0 | 21.2.1 | 6 of 6 as expected |
| [`cephfs/retained_snapshot_full_pool`](cephfs/retained_snapshot_full_pool/) | Retaining a CephFS snapshot when the cluster is full | 67330 | 19.2.6 20.2.0 | 19.2.7 20.2.1 | 4 of 4 as expected |
| [`cephfs/root_dirfrag_split_mds_stuck`](cephfs/root_dirfrag_split_mds_stuck/) | MDS restart after a split of the root directory | 72043 | 17.2.8 18.2.8 19.2.9 20.2.6 | 21.2.0 | 5 of 5 as expected |
| [`cephfs/same_named_subvolumes_share_namespace`](cephfs/same_named_subvolumes_share_namespace/) | Isolated subvolumes with one name in two groups share a RADOS namespace | 70668 | 19.2.2 19.2.3 | 19.2.4 19.2.5 20.2.4 | 5 of 5 as expected |
| [`cephfs/snap_schedule_ignores_mds_snap_limit`](cephfs/snap_schedule_ignores_mds_snap_limit/) | Retention of scheduled snapshots with a raised limit | 65895 | 17.2.8 18.2.4 19.2.3 | 18.2.5 19.2.4 | 5 of 5 as expected |
| [`cephfs/snapshot_of_deleted_directory_refused`](cephfs/snapshot_of_deleted_directory_refused/) | A snapshot of a deleted directory is refused to a path-restricted client | 66828 | 19.2.2 | 19.2.3 19.2.4 19.2.5 20.2.4 | 5 of 5 as expected, 5 by earlier code |
| [`cephfs/snapshot_readdir_eviction`](cephfs/snapshot_readdir_eviction/) | Snapshot directory consistency across client cache eviction | 82652 | 19.2.8 20.2.6 21.2.2 |  | 3 of 3 as expected, 3 by earlier code |
| [`cephfs/statfs_mixed_quota`](cephfs/statfs_mixed_quota/) | statfs below a byte quota and a nearer file quota | 73487, 73870, 73871 | 20.2.1 20.2.4 | 19.2.4 19.2.5 20.2.5 | 5 of 5 as expected |
| [`cephfs/subvolume_deauthorize_drops_mon_cap`](cephfs/subvolume_deauthorize_drops_mon_cap/) | Capabilities of a key after it loses one of its subvolumes | 67708 | 17.2.8 18.2.7 19.2.9 20.2.0 | 18.2.8 20.2.1 21.2.0 | 7 of 7 as expected |
| [`cephfs/takeover_stuck_when_directory_object_missing`](cephfs/takeover_stuck_when_directory_object_missing/) | Start of an MDS rank when the object of a directory with open files is missing | 79454 | 18.2.0 18.2.8 19.2.8 20.2.6 21.2.0 | 17.2.8 19.2.9 21.2.1 | 8 of 8 as expected |
| [`cephfs/tell_down_mds_rank_client_abort`](cephfs/tell_down_mds_rank_client_abort/) | Command to an MDS rank that is down | 61844 | 17.2.8 18.2.4 19.2.0 | 18.2.5 19.2.1 20.2.0 | 6 of 6 as expected, 6 by earlier code |
| [`cephfs/uid_restricted_caps_lose_writes`](cephfs/uid_restricted_caps_lose_writes/) | Writes with MDS capabilities for one user ID | 57154 | 17.2.8 18.2.2 | 18.2.4 19.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`cephfs/unknown_retention_period_prunes_all`](cephfs/unknown_retention_period_prunes_all/) | Retention with an unknown period | 72131 | 17.2.8 18.2.8 19.2.4 20.2.2 | 19.2.5 20.2.3 | 6 of 6 as expected, 6 by earlier code |
| [`cephfs/zero_length_sync_read_aborts_libcephfs`](cephfs/zero_length_sync_read_aborts_libcephfs/) | Zero-length read with O_SYNC | 73037 | 17.2.8 18.2.8 19.2.9 20.2.6 | 21.2.0 | 5 of 5 as expected, 5 by earlier code |

### Defects: mgr

| Experiment | Subject | Ceph Tracker | Affected | Not affected | Data |
| --- | --- | --- | --- | --- | --- |
| [`mgr/autoscaler_unmanaged_pool_uses_budget`](mgr/autoscaler_unmanaged_pool_uses_budget/) | PG autoscaler without a budget for bulk pools | 81130 | 20.2.5 20.2.6 21.2.0 | 19.2.9 20.2.4 21.2.1 | 6 of 6 as expected, 6 by earlier code |
| [`mgr/autoscaler_zero_target_per_root`](mgr/autoscaler_zero_target_per_root/) | PG autoscaler with overlapping roots and a small target | 81357 | 20.2.5 20.2.6 | 19.2.9 20.2.4 21.2.0 21.2.1 | 6 of 6 as expected, 6 by earlier code |
| [`mgr/command_for_standby_runs_on_active_mgr`](mgr/command_for_standby_runs_on_active_mgr/) | Manager command for a named standby | 83015 | 21.2.0 21.2.2 | 20.2.6 | 3 of 3 as expected |
| [`mgr/dot_subvolume_name_marks_parent_directory`](mgr/dot_subvolume_name_marks_parent_directory/) | Subvolume names that lead to a parent directory | 79962 | 17.2.8 18.2.8 19.2.8 20.2.6 21.2.2 | 19.2.9 | 6 of 6 as expected |
| [`mgr/mon_status_json_lacks_mgr_names`](mgr/mon_status_json_lacks_mgr_names/) | Names of the managers in the structured cluster status | 78182 | 17.2.8 18.2.8 19.2.9 20.2.6 21.2.0 | 21.2.1 | 6 of 6 as expected, 6 by earlier code |
| [`mgr/ok_to_stop_checks_only_last_osd`](mgr/ok_to_stop_checks_only_last_osd/) | Check for a safe stop of several OSDs | 81468 | 20.2.2 20.2.6 21.2.0 | 19.2.9 20.2.1 21.2.1 | 6 of 6 as expected |
| [`mgr/ok_to_upgrade_bucket_type_is_invalid_argument`](mgr/ok_to_upgrade_bucket_type_is_invalid_argument/) | Upgrade check of a bucket with an unsupported type | 83338 | 20.2.2 20.2.6 21.2.0 21.2.2 |  | 4 of 4 as expected |
| [`mgr/ok_to_upgrade_refuses_release_version`](mgr/ok_to_upgrade_refuses_release_version/) | Upgrade check with the version of a release | 85527 | 20.2.2 20.2.6 21.2.0 21.2.2 |  | 4 of 4 as expected |
| [`mgr/pg_merge_primary_override`](mgr/pg_merge_primary_override/) | A primary override on the merge target can stall a PG merge | 76731 | 19.2.6 20.2.4 | 19.2.7 20.2.5 21.2.0 | 5 of 5 as expected |
| [`mgr/prometheus_rbd_pool_list_change_breaks_scrape`](mgr/prometheus_rbd_pool_list_change_breaks_scrape/) | Prometheus module and a shorter list of RBD pools | 81782 | 17.2.8 18.2.8 19.2.8 20.2.6 21.2.0 | 19.2.9 21.2.1 | 7 of 7 as expected, 7 by earlier code |
| [`mgr/session_dropped_on_idle_timeout`](mgr/session_dropped_on_idle_timeout/) | Session of a reporting daemon with the manager | 81784 | 17.2.8 18.2.8 19.2.9 20.2.6 21.2.0 | 21.2.1 | 6 of 6 as expected |

### Defects: mon

| Experiment | Subject | Ceph Tracker | Affected | Not affected | Data |
| --- | --- | --- | --- | --- | --- |
| [`mon/auth_caps_as_string_aborts_mon`](mon/auth_caps_as_string_aborts_mon/) | Auth command with its caps in one string | 54558 | 17.2.3 | 17.2.4 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`mon/blaum_roth_profile_with_bad_w_aborts_mon`](mon/blaum_roth_profile_with_bad_w_aborts_mon/) | Erasure code profile with a w that is not a number | 84565 | 21.2.0 21.2.2 | 20.2.6 | 3 of 3 as expected |
| [`mon/blocklist_entry_keeps_first_expiry`](mon/blocklist_entry_keeps_first_expiry/) | New expiry time for an entry of the blocklist | 85690 | 17.2.8 18.2.8 19.2.9 20.2.6 21.2.2 |  | 5 of 5 as expected |
| [`mon/config_target_whitespace_not_trimmed`](mon/config_target_whitespace_not_trimmed/) | Configuration target with trailing spaces | 77598 | 17.2.8 18.2.8 19.2.9 20.2.2 | 20.2.3 21.2.0 | 6 of 6 as expected |
| [`mon/dns_srv_reply_over_512_bytes`](mon/dns_srv_reply_over_512_bytes/) | Monitors from a long DNS SRV reply | 68064 | 17.2.8 18.2.8 19.2.9 20.2.6 | 21.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`mon/fs_authorize_changes_existing_caps`](mon/fs_authorize_changes_existing_caps/) | Authorization of a client that already has other rights | 82226 | 19.2.0 19.2.9 20.2.6 21.2.2 | 18.2.8 | 5 of 5 as expected |
| [`mon/fs_authorize_multi_cap_abort`](mon/fs_authorize_multi_cap_abort/) | Authorization of a client for two paths | 64127 | 19.2.0 | 19.2.1 | 2 of 2 as expected |
| [`mon/fs_new_with_standby_replay_aborts_mon`](mon/fs_new_with_standby_replay_aborts_mon/) | Creation of a filesystem that allows standby-replay | 80550 | 20.2.0 20.2.6 21.2.0 21.2.2 |  | 4 of 4 as expected |
| [`mon/health_mute_bad_ttl_abort`](mon/health_mute_bad_ttl_abort/) | Health mute with a duration in an unknown unit | 58003 | 17.2.7 | 17.2.8 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`mon/isa_profile_without_technique_aborts_mon`](mon/isa_profile_without_technique_aborts_mon/) | Profile for the ISA plugin without a technique | 81426 | 21.2.0 21.2.2 | 20.2.6 | 3 of 3 as expected |
| [`mon/limited_client_aborts_mon_when_default_fs_hidden`](mon/limited_client_aborts_mon_when_default_fs_hidden/) | Command about a rank from a client of one filesystem | 83984 | 17.2.8 18.2.8 19.2.9 20.2.6 21.2.2 |  | 5 of 5 as expected |
| [`mon/log_ack_peon`](mon/log_ack_peon/) | Cluster log acknowledgements through a peon | 81604, 81511, 70380 | 19.2.3 19.2.5 19.2.8 20.2.0 20.2.4 20.2.6 21.2.0 21.2.2 | 19.2.2 | 9 of 9 as expected |
| [`mon/missing_command_argument_aborts_mon/pg-map`](mon/missing_command_argument_aborts_mon/) | Monitor commands without a required argument: pg map without a placement group | 84565 | 18.2.8 19.2.9 20.2.6 21.2.2 | 17.2.8 | 5 of 5 as expected |
| [`mon/missing_command_argument_aborts_mon/setmaxosd`](mon/missing_command_argument_aborts_mon/) | Monitor commands without a required argument: osd setmaxosd without a number | 84565 | 17.2.8 18.2.8 19.2.9 20.2.6 21.2.2 |  | 5 of 5 as expected |
| [`mon/missing_command_argument_aborts_mon/set-full-ratio`](mon/missing_command_argument_aborts_mon/) | Monitor commands without a required argument: osd set-full-ratio without a ratio | 84565 | 17.2.8 18.2.8 19.2.9 20.2.6 21.2.2 |  | 5 of 5 as expected |
| [`mon/missing_command_argument_aborts_mon/reweight`](mon/missing_command_argument_aborts_mon/) | Monitor commands without a required argument: osd reweight without a weight | 84565 | 17.2.8 18.2.8 19.2.9 20.2.6 21.2.2 |  | 5 of 5 as expected |
| [`mon/osd_destroy_during_kv_proposal_mon_abort`](mon/osd_destroy_during_kv_proposal_mon_abort/) | Destruction of an OSD during a config-key change | 59813 | 17.2.8 18.2.4 | 18.2.5 19.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`mon/pool_created_in_degraded_stretch_mode`](mon/pool_created_in_degraded_stretch_mode/) | Pool created while a stretch cluster has lost a datacenter | 81390 | 17.2.8 18.2.8 19.2.8 20.2.6 21.2.0 | 19.2.9 21.2.1 | 7 of 7 as expected |
| [`mon/repeer_optimized_ec_pg_aborts_mon`](mon/repeer_optimized_ec_pg_aborts_mon/) | Repeering of an optimized EC pool | 73897 | 20.2.0 | 20.2.1 | 2 of 2 as expected, 2 by earlier code |
| [`mon/stretch_bad_mon_location_abort`](mon/stretch_bad_mon_location_abort/) | Monitor with an unknown location in stretch mode | 63861 | 17.2.8 18.2.7 19.2.2 | 18.2.8 19.2.3 | 5 of 5 as expected, 5 by earlier code |
| [`mon/stretch_election_stuck_after_return`](mon/stretch_election_stuck_after_return/) | Monitor elections after the return of a datacenter in stretch mode | 63183 | 17.2.7 18.2.0 | 17.2.8 18.2.1 19.2.0 | 5 of 5 as expected |

### Defects: osd

| Experiment | Subject | Ceph Tracker | Affected | Not affected | Data |
| --- | --- | --- | --- | --- | --- |
| [`osd/copy_from_leaves_stale_omap_on_recovered_replica`](osd/copy_from_leaves_stale_omap_on_recovered_replica/) | Copy over an object with omap while its replicas are down | 81367 | 17.2.8 18.2.8 19.2.9 20.2.6 21.2.0 | 21.2.1 | 6 of 6 as expected |
| [`osd/ec_async_recovery_below_min_size`](osd/ec_async_recovery_below_min_size/) | Asynchronous recovery of an EC pool and min_size | 62338 | 17.2.7 18.2.4 | 17.2.8 18.2.5 19.2.0 | 5 of 5 as expected |
| [`osd/ec_pool_reuses_stale_crush_rule`](osd/ec_pool_reuses_stale_crush_rule/) | CRUSH rule of a deleted erasure coded pool | 62826 | 17.2.8 18.2.8 19.2.9 20.2.2 | 20.2.3 21.2.0 | 6 of 6 as expected |
| [`osd/ec_truncate_zero_then_up_abort`](osd/ec_truncate_zero_then_up_abort/) | Truncate to zero and then up in one operation on an erasure coded pool | 65509 | 17.2.7 18.2.8 19.2.9 | 17.2.8 20.2.0 | 5 of 5 as expected |
| [`osd/ec_write_with_truncate_zeroes_object_end`](osd/ec_write_with_truncate_zeroes_object_end/) | Write and truncate in one operation on an erasure coded pool | 82864 | 17.2.8 18.2.8 19.2.8 20.2.6 21.2.2 | 19.2.9 | 6 of 6 as expected |
| [`osd/fast_ec_truncate_stripe_aligned`](osd/fast_ec_truncate_stripe_aligned/) | Truncate to a whole stripe on an optimized erasure coded pool | 74128 | 20.2.0 | 20.2.1 20.2.6 21.2.0 | 4 of 4 as expected |
| [`osd/free_score_reports_missing_wal_device`](osd/free_score_reports_missing_wal_device/) | Free space scores and devices that an OSD does not have | 77462 | 17.2.8 18.2.8 19.2.9 20.2.6 21.2.0 | 21.2.1 | 6 of 6 as expected |
| [`osd/librados_remove_hangs_when_full`](osd/librados_remove_hangs_when_full/) | Removal of an object from a full pool | 64558 | 17.2.7 18.2.4 19.2.0 | 17.2.8 18.2.5 19.2.1 | 6 of 6 as expected |
| [`osd/mclock_limit_stays_after_profile_change`](osd/mclock_limit_stays_after_profile_change/) | Recovery limit of a custom mClock profile after the return to a built-in one | 84391 | 17.2.8 18.2.8 19.2.9 20.2.6 | 21.2.0 | 5 of 5 as expected |
| [`osd/optimized_ec_deferred_create_short_pg_temp`](osd/optimized_ec_deferred_create_short_pg_temp/) | Resumed creation of placement groups in an optimized EC pool | 76387 | 20.2.1 | 20.2.2 21.2.0 | 3 of 3 as expected |
| [`osd/pybind_writeop_zero_swapped`](osd/pybind_writeop_zero_swapped/) | The range that WriteOp.zero of the Python binding zeroes | 67471 | 17.2.8 18.2.8 19.2.3 | 19.2.4 20.2.0 | 5 of 5 as expected |

### Defects: rbd

| Experiment | Subject | Ceph Tracker | Affected | Not affected | Data |
| --- | --- | --- | --- | --- | --- |
| [`rbd/ec_sparse_read_past_end`](rbd/ec_sparse_read_past_end/) | Reply to a sparse read behind the written part of an RBD object on an erasure coded pool | 74394 | 17.2.8 18.2.8 19.2.3 20.2.2 | 19.2.4 20.2.3 21.2.0 | 7 of 7 as expected |
| [`rbd/encrypted_fast_diff_offsets`](rbd/encrypted_fast_diff_offsets/) | Offsets of a fast diff of an encrypted image | 66570 | 17.2.7 18.2.4 | 17.2.8 18.2.5 19.2.0 | 5 of 5 as expected |
| [`rbd/encrypted_migration_source_returns_ciphertext`](rbd/encrypted_migration_source_returns_ciphertext/) | Reads of an encrypted image during its migration | 53674 | 17.2.7 | 17.2.8 18.2.5 19.2.1 | 4 of 4 as expected |
| [`rbd/force_promote_user_snap_crash`](rbd/force_promote_user_snap_crash/) | Forced promotion after a user snapshot | 70075 | 17.2.8 18.2.4 19.2.2 | 18.2.5 19.2.3 20.2.0 | 6 of 6 as expected |
| [`rbd/group_image_namespace/add`](rbd/group_image_namespace/) | Namespace selection in RBD group membership commands: Group image add ignores the prefixed namespace options | 69324 | 18.2.4 19.2.0 | 18.2.5 19.2.1 | 4 of 4 as expected |
| [`rbd/group_image_namespace/remove`](rbd/group_image_namespace/) | Namespace selection in RBD group membership commands: Group image remove ignores the prefixed namespace options | 69324 | 18.2.4 19.2.0 | 18.2.5 19.2.1 | 4 of 4 as expected |
| [`rbd/group_rollback_removed_image`](rbd/group_rollback_removed_image/) | Rollback of a group snapshot with a removed image | 66300 | 17.2.7 18.2.4 | 17.2.8 18.2.5 19.2.0 | 5 of 5 as expected |
| [`rbd/group_snap_default_quiesce`](rbd/group_snap_default_quiesce/) | Default quiesce policy for RBD group snapshots | 70632 | 18.2.7 19.2.2 | 18.2.8 19.2.3 | 4 of 4 as expected |
| [`rbd/group_snap_late_complete`](rbd/group_snap_late_complete/) | A removed RBD group snapshot reappears after a late COMPLETE update | 81590 | 20.2.4 20.2.6 21.2.0 21.2.2 |  | 4 of 4 as expected, 4 by earlier code |
| [`rbd/group_snap_list_over_64`](rbd/group_snap_list_over_64/) | The list of more than 64 group snapshots | 57066 | 17.2.5 | 17.2.6 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rbd/mirror_demote_restart`](rbd/mirror_demote_restart/) | Restarting an RBD mirror receiver during demotion | 73528 | 19.2.3 20.2.0 | 19.2.4 20.2.1 | 4 of 4 as expected |
| [`rbd/mirror_resume_checkpoint`](rbd/mirror_resume_checkpoint/) | Checking the first object copied after an RBD mirror restart | 83225 | 19.2.4 19.2.8 20.2.1 20.2.6 21.2.2 |  | 5 of 5 as expected |
| [`rbd/mirror_unlink_trashed_snapshot`](rbd/mirror_unlink_trashed_snapshot/) | Unlinking a receiver from a trashed RBD mirror snapshot | 68279 | 19.2.3 20.2.1 | 19.2.4 20.2.2 | 4 of 4 as expected |
| [`rbd/namer_prints_name_for_missing_device`](rbd/namer_prints_name_for_missing_device/) | Name of a missing RBD device | 79659 | 17.2.8 18.2.8 19.2.8 20.2.6 21.2.0 | 19.2.9 21.2.1 | 7 of 7 as expected, 7 by earlier code |
| [`rbd/perf_data_pool`](rbd/perf_data_pool/) | Filtering RBD image statistics by an EC data pool | 75480 | 19.2.5 19.2.6 20.2.4 20.2.6 21.2.0 | 19.2.7 21.2.1 | 7 of 7 as expected |
| [`rbd/pool_removal_stops_rbd_task_queue`](rbd/pool_removal_stops_rbd_task_queue/) | RBD task of a deleted pool | 52932 | 17.2.5 | 17.2.6 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rbd/python_encryption_load2_rejects_text`](rbd/python_encryption_load2_rejects_text/) | Text passphrases in encryption_load2 | 80552 | 18.2.8 19.2.8 20.2.6 21.2.0 | 19.2.9 21.2.1 | 6 of 6 as expected |
| [`rbd/python_group_images_missing_group_is_empty`](rbd/python_group_images_missing_group_is_empty/) | Images of a missing group | 78108 | 17.2.8 18.2.8 19.2.9 20.2.6 | 21.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rbd/python_group_snaps_missing_group_crashes`](rbd/python_group_snaps_missing_group_crashes/) | Snapshots of a missing group in Python | 78034 | 20.2.0 20.2.4 | 17.2.8 18.2.8 19.2.9 20.2.5 21.2.0 | 7 of 7 as expected |
| [`rbd/regrown_range_missing_in_fast_diff`](rbd/regrown_range_missing_in_fast_diff/) | Fast diff of an image that shrank and grew again | 84719 | 17.2.8 18.2.4 18.2.8 19.2.9 20.2.6 21.2.2 | 17.2.7 18.2.2 | 8 of 8 as expected |
| [`rbd/rollback_missing_in_fast_diff`](rbd/rollback_missing_in_fast_diff/) | Fast diff after a rollback of an image | 82974, 84713 | 17.2.8 18.2.8 19.2.9 20.2.6 21.2.2 |  | 5 of 5 as expected |
| [`rbd/schedule_remove`](rbd/schedule_remove/) | Malformed RBD schedule removal | 70640, 70675 | 19.2.2 | 19.2.3 20.2.4 21.2.0 | 4 of 4 as expected |
| [`rbd/support_blocklist_stops_schedules`](rbd/support_blocklist_stops_schedules/) | Mirror snapshot schedule after a blocklisted manager client | 56724 | 17.2.6 | 17.2.7 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rbd/trash_purge_timezone`](rbd/trash_purge_timezone/) | Python RBD trash purge across client timezones | 80938 | 19.2.5 19.2.8 20.2.4 20.2.6 21.2.0 21.2.2 |  | 6 of 6 as expected |

### Defects: rgw

| Experiment | Subject | Ceph Tracker | Affected | Not affected | Data |
| --- | --- | --- | --- | --- | --- |
| [`rgw/abort_during_complete_removes_tail_data`](rgw/abort_during_complete_removes_tail_data/) | Abort during the completion of an upload | 68982 | 17.2.8 18.2.4 19.2.2 | 18.2.5 18.2.8 19.2.3 | 6 of 6 as expected |
| [`rgw/acl_change_not_replicated`](rgw/acl_change_not_replicated/) | Replication of a changed object ACL | 64022 | 17.2.8 18.2.4 | 17.2.7 18.2.5 19.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/admin_copy_to_self_crash`](rgw/admin_copy_to_self_crash/) | RGW copy of an object onto itself by a system user | 58035 | 17.2.8 | 18.2.0 19.2.0 20.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/admin_object_put_versioned_overwrite`](rgw/admin_object_put_versioned_overwrite/) | radosgw-admin object put in a versioned bucket | 74246 | 17.2.8 18.2.8 19.2.9 20.2.6 | 21.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/anonymous_topic_operations_allowed`](rgw/anonymous_topic_operations_allowed/) | Anonymous creation of an RGW notification topic | 58167 | 17.2.8 | 18.2.0 19.2.0 20.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/append_other_storage_class_unreadable`](rgw/append_other_storage_class_unreadable/) | Append with another storage class | 53902 | 17.2.7 | 17.2.8 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/archive_zone_object_sync_wipes_bucket_attrs`](rgw/archive_zone_object_sync_wipes_bucket_attrs/) | Bucket policy and tags in an archive zone | 61188 | 17.2.8 | 18.2.0 | 2 of 2 as expected, 2 by earlier code |
| [`rgw/autotrim_removes_archived_bucket`](rgw/autotrim_removes_archived_bucket/) | Autotrim in an archive zone | 78364 | 20.2.0 20.2.4 | 19.2.9 20.2.5 21.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/bad_trailer_signature_abort`](rgw/bad_trailer_signature_abort/) | Wrong signature of a trailer in a chunked upload | 72253 | 18.2.5 18.2.8 | 19.2.0 20.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/beast_stops_accepting_on_fd_exhaustion`](rgw/beast_stops_accepting_on_fd_exhaustion/) | RGW listener after a lack of file descriptors | 67338 | 17.2.8 18.2.8 19.2.0 | 19.2.1 20.2.0 | 5 of 5 as expected |
| [`rgw/bi_list_ignores_max_entries`](rgw/bi_list_ignores_max_entries/) | Limit of bi list | 78512 | 17.2.8 18.2.8 19.2.9 20.2.6 | 21.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/bi_list_unicode_loop`](rgw/bi_list_unicode_loop/) | Bucket index listing with non-ASCII names | 74207 | 17.2.8 18.2.8 19.2.8 20.2.6 | 19.2.9 21.2.0 | 6 of 6 as expected, 6 by earlier code |
| [`rgw/bucket_name_colon_crashes_radosgw`](rgw/bucket_name_colon_crashes_radosgw/) | RGW request for a bucket name that ends in a colon | 58111, 55765 | 17.2.5 | 17.2.6 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/bypass_gc_removes_shared_copy_tail`](rgw/bypass_gc_removes_shared_copy_tail/) | Removal of a bucket with copied objects | 73348 | 17.2.8 18.2.7 19.2.3 20.2.0 | 18.2.8 19.2.4 20.2.1 | 7 of 7 as expected, 7 by earlier code |
| [`rgw/cloud_restore_days_zero_stuck`](rgw/cloud_restore_days_zero_stuck/) | Restore from the cloud for zero days | 75354 | 20.2.6 | 21.2.0 | 2 of 2 as expected, 2 by earlier code |
| [`rgw/compressed_copy_accounting`](rgw/compressed_copy_accounting/) | Logical size after copying a compressed object | 75715, 75716, 78258, 78260, 78259, 78255, 78257, 78256 | 20.2.3 20.2.4 | 20.2.5 21.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/copy_delete_grows_refcount_attribute`](rgw/copy_delete_grows_refcount_attribute/) | References of copied objects | 81312 | 17.2.8 18.2.8 19.2.8 20.2.6 21.2.0 | 19.2.9 21.2.1 | 7 of 7 as expected, 7 by earlier code |
| [`rgw/copy_in_place_loses_tail`](rgw/copy_in_place_loses_tail/) | A copy of a large object onto itself | 70746 | 19.2.1 | 18.2.4 18.2.8 19.2.2 20.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/copy_source_preconditions_ignored`](rgw/copy_source_preconditions_ignored/) | RGW CopyObject with preconditions on the source | 53945 | 17.2.7 | 17.2.8 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/cors_wildcard_space_crash`](rgw/cors_wildcard_space_crash/) | RGW CORS rule with a wildcard and a space | 64953 | 17.2.7 18.2.2 | 17.2.8 18.2.4 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/datalog_add_entry_deadlock`](rgw/datalog_add_entry_deadlock/) | Data log blocks all threads | 63373 | 18.2.0 18.2.2 | 17.2.8 18.2.4 | 4 of 4 as expected |
| [`rgw/dedup_estimate_refcount_overflow_abort`](rgw/dedup_estimate_refcount_overflow_abort/) | Dedup estimate with many copies of an object | 73973 | 20.2.6 | 21.2.0 | 2 of 2 as expected, 2 by earlier code |
| [`rgw/dot_keys_not_replicated`](rgw/dot_keys_not_replicated/) | Replication of the keys . and .. | 64366 | 17.2.8 18.2.4 | 18.2.5 19.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/empty_copy_source_header_aborts_rgw`](rgw/empty_copy_source_header_aborts_rgw/) | RGW PUT with an empty copy source header | 72669 | 17.2.8 18.2.8 19.2.4 20.2.1 | 19.2.5 20.2.2 21.2.0 | 7 of 7 as expected, 7 by earlier code |
| [`rgw/empty_sse_header`](rgw/empty_sse_header/) | RGW PUT with an empty server-side encryption header | 79506, 80258, 80260, 80259 | 20.2.4 | 20.2.5 21.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/encrypted_multipart_transition`](rgw/encrypted_multipart_transition/) | Reading an SSE-C multipart object after lifecycle transition | 23264 | 19.2.6 20.2.1 | 19.2.7 20.2.2 | 4 of 4 as expected |
| [`rgw/failback_aborts_secondary_gateway`](rgw/failback_aborts_secondary_gateway/) | Failback to the first zone | 80439 | 20.2.6 21.2.0 | 21.2.1 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/failed_full_sync_not_retried`](rgw/failed_full_sync_not_retried/) | Bucket that fails during the full data sync of a zone | 81830 | 18.2.8 19.2.8 20.2.6 21.2.2 | 17.2.8 19.2.9 | 6 of 6 as expected |
| [`rgw/full_sync_percent_key_stuck`](rgw/full_sync_percent_key_stuck/) | Full sync of keys with a percent sign | 71998 | 17.2.8 18.2.8 19.2.8 | 19.2.9 20.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/gap_list_reports_existing_objects`](rgw/gap_list_reports_existing_objects/) | Gap list and keys with an underscore | 80918 | 17.2.8 18.2.8 19.2.9 20.2.6 21.2.0 | 21.2.1 | 6 of 6 as expected, 6 by earlier code |
| [`rgw/gc_max_objs_live_increase_crash`](rgw/gc_max_objs_live_increase_crash/) | More garbage collection shards on a running gateway | 75958 | 17.2.8 18.2.8 19.2.6 20.2.2 | 19.2.7 20.2.3 | 6 of 6 as expected, 6 by earlier code |
| [`rgw/gc_shard_stops_on_deleted_pool`](rgw/gc_shard_stops_on_deleted_pool/) | Garbage collection and a deleted pool | 68169 | 17.2.8 18.2.8 19.2.9 20.2.6 | 21.2.0 | 5 of 5 as expected |
| [`rgw/head_write_timeout_deletes_tails`](rgw/head_write_timeout_deletes_tails/) | Timeout of the write of a head object | 57519 | 17.2.5 | 17.2.6 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/iam_arn_condition_never_matches`](rgw/iam_arn_condition_never_matches/) | ARN operators in the condition of a bucket policy | 70481 | 17.2.8 18.2.7 19.2.2 | 18.2.8 19.2.3 20.2.0 | 6 of 6 as expected, 6 by earlier code |
| [`rgw/iam_null_condition_ignores_value`](rgw/iam_null_condition_ignores_value/) | The value of a Null condition in a bucket policy | 74736 | 17.2.8 18.2.8 19.2.8 20.2.2 | 19.2.9 20.2.3 | 6 of 6 as expected, 6 by earlier code |
| [`rgw/indexless_bucket_quota_sync_assert`](rgw/indexless_bucket_quota_sync_assert/) | Quota thread and a bucket without an index | 63170 | 18.2.2 | 17.2.8 18.2.4 19.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/lc_dm_expiration_page_boundary`](rgw/lc_dm_expiration_page_boundary/) | Lifecycle expiration of a delete marker at the end of a page | 73539 | 17.2.8 18.2.8 19.2.8 20.2.1 | 19.2.9 20.2.2 | 6 of 6 as expected, 6 by earlier code |
| [`rgw/lc_expiration_removes_page_end_delete_marker`](rgw/lc_expiration_removes_page_end_delete_marker/) | Lifecycle and a delete marker at the end of a page | 55168 | 17.2.8 | 18.2.0 | 2 of 2 as expected, 2 by earlier code |
| [`rgw/lc_expiry_versioning_suspended`](rgw/lc_expiry_versioning_suspended/) | Lifecycle expiration in a bucket with suspended versioning | 65772 | 17.2.8 18.2.8 19.2.0 | 19.2.1 20.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/lc_max_worker_above_ten_aborts`](rgw/lc_max_worker_above_ten_aborts/) | More than ten lifecycle workers | 69459 | 17.2.8 18.2.4 19.2.2 | 18.2.5 19.2.3 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/legacy_replication_destination`](rgw/legacy_replication_destination/) | Reading a replication destination written by Squid | 75770 | 20.2.2 | 19.2.5 20.2.3 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/lifecycle_expiration_header`](rgw/lifecycle_expiration_header/) | Lifecycle expiration headers on versioned objects | 77564, 78565, 78567, 78566 | 19.2.5 20.2.4 | 20.2.5 21.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/list_buckets_truncated`](rgw/list_buckets_truncated/) | RGW list of more buckets than one chunk | 57901 | 17.2.5 | 17.2.6 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/long_key_location_leaks_memory`](rgw/long_key_location_leaks_memory/) | The Location of a multipart upload with a long key | 68658 | 17.2.8 18.2.4 19.2.2 | 18.2.5 19.2.3 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/lua_copyfrom_access_crashes_gateway`](rgw/lua_copyfrom_access_crashes_gateway/) | Lua script of RGW that reads the source of a copy | 59381 | 17.2.7 18.2.2 | 17.2.8 18.2.4 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/multi_delete_leaves_version_readable`](rgw/multi_delete_leaves_version_readable/) | DeleteObjects with a version and one that does not exist | 80886, 72375 | 19.2.4 19.2.9 20.2.1 20.2.6 21.2.0 | 19.2.3 20.2.0 21.2.1 | 8 of 8 as expected |
| [`rgw/multidelete_notification_use_after_free`](rgw/multidelete_notification_use_after_free/) | DeleteObjects on a bucket with notifications | 63580 | 17.2.7 18.2.4 | 17.2.6 17.2.8 18.2.5 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/multipart_complete_ignores_if_none_match`](rgw/multipart_complete_ignores_if_none_match/) | If-None-Match for the completion of a multipart upload | 73076 | 17.2.8 18.2.8 19.2.9 20.2.0 | 20.2.1 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/multipart_complete_overlap_gc`](rgw/multipart_complete_overlap_gc/) | Overlapping completions of an upload | 75375 | 17.2.8 18.2.8 19.2.9 20.2.6 | 21.2.0 | 5 of 5 as expected |
| [`rgw/multipart_completion_replay_etag`](rgw/multipart_completion_replay_etag/) | ETag on a repeated multipart completion | 75999 | 19.2.6 20.2.2 | 19.2.7 20.2.3 | 4 of 4 as expected |
| [`rgw/multipart_ignores_bucket_default_encryption`](rgw/multipart_ignores_bucket_default_encryption/) | Multipart uploads and the default encryption of a bucket | 59218 | 17.2.8 | 18.2.0 | 2 of 2 as expected |
| [`rgw/multipart_object_lock_headers_dropped`](rgw/multipart_object_lock_headers_dropped/) | RGW object lock headers of a multipart upload | 63724 | 17.2.8 18.2.8 | 19.2.0 20.2.0 21.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/multipart_object_tags_unreadable`](rgw/multipart_object_tags_unreadable/) | Tags of a multipart upload | 74917 | 17.2.8 18.2.8 19.2.3 | 19.2.4 20.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/multipart_part_storage_class`](rgw/multipart_part_storage_class/) | Reading numbered parts from a separate storage pool | 81780, 82245, 82244 | 18.2.8 19.2.0 19.2.5 19.2.8 20.2.4 20.2.5 20.2.6 21.2.0 21.2.2 |  | 9 of 9 as expected, 9 by earlier code |
| [`rgw/multisite_attr_change_on_secondary_not_synced`](rgw/multisite_attr_change_on_secondary_not_synced/) | Replication of changed attributes back to the first zone | 72950 | 18.2.8 19.2.9 20.2.6 | 21.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/multisite_local_unlink_olh_epoch`](rgw/multisite_local_unlink_olh_epoch/) | Current version after deletes in another zone | 75340 | 17.2.8 18.2.8 19.2.9 20.2.6 | 21.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/multisite_object_lock_sync`](rgw/multisite_object_lock_sync/) | Default retention across RGW zones | 71157, 73069 | 19.2.5 20.2.4 | 20.2.5 21.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/multisite_suspended_versioning_delete_not_synced`](rgw/multisite_suspended_versioning_delete_not_synced/) | Replication of a delete in a bucket with suspended versioning | 73540 | 17.2.8 18.2.8 19.2.8 20.2.1 | 19.2.9 20.2.2 | 6 of 6 as expected, 6 by earlier code |
| [`rgw/object_lock_date_past_2106`](rgw/object_lock_date_past_2106/) | RGW object lock retention until a date after 2106 | 63537 | 17.2.7 18.2.2 | 17.2.8 18.2.4 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/object_lock_days_overflow`](rgw/object_lock_days_overflow/) | RGW default retention of more than 24855 days | 56993 | 17.2.7 18.2.0 | 17.2.8 18.2.1 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/olh_rollback_changes_mtime`](rgw/olh_rollback_changes_mtime/) | Time of an object after a failed write | 81668 | 17.2.8 18.2.8 19.2.9 20.2.6 21.2.0 | 21.2.1 | 6 of 6 as expected, 6 by earlier code |
| [`rgw/omap_datalog_info_without_shard`](rgw/omap_datalog_info_without_shard/) | Status of a data log of type omap that has no entries | 83065 | 20.2.0 20.2.6 | 19.2.9 21.2.0 21.2.2 | 5 of 5 as expected |
| [`rgw/opa_authorization_bucket_request_crash`](rgw/opa_authorization_bucket_request_crash/) | RGW OPA authorization of a request without an object | 55286 | 17.2.3 | 17.2.4 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/over_1024_persistent_topics_stall_notifications`](rgw/over_1024_persistent_topics_stall_notifications/) | More than 1024 persistent notification topics | 73812 | 17.2.8 18.2.8 19.2.8 20.2.2 | 19.2.9 20.2.3 | 6 of 6 as expected |
| [`rgw/part_number_get_returns_ciphertext`](rgw/part_number_get_returns_ciphertext/) | A read by part number of an encrypted object | 68292 | 18.2.8 19.2.0 | 18.2.7 19.2.1 20.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/persistent_topic_queue_shared_by_tenants`](rgw/persistent_topic_queue_shared_by_tenants/) | Persistent topics of the same name in two tenants | 63018 | 17.2.8 18.2.8 | 19.2.0 | 3 of 3 as expected |
| [`rgw/policy_string_not_equals_multiple_values`](rgw/policy_string_not_equals_multiple_values/) | StringNotEquals with several values in a bucket policy | 73146 | 17.2.8 18.2.8 19.2.8 20.2.2 | 19.2.9 20.2.3 | 6 of 6 as expected, 6 by earlier code |
| [`rgw/policy_wildcard_no_backtracking`](rgw/policy_wildcard_no_backtracking/) | Wildcards in RGW policy resources | 62292 | 17.2.7 18.2.4 | 17.2.8 18.2.5 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/post_object_policy_crash`](rgw/post_object_policy_crash/) | RGW form upload to a bucket with a policy | 57911 | 17.2.5 | 17.2.6 18.2.0 | 3 of 3 as expected |
| [`rgw/post_policy_bucket_field_override`](rgw/post_policy_bucket_field_override/) | RGW browser upload with a bucket field in the form | 63004 | 17.2.6 18.2.0 | 17.2.7 18.2.1 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/post_usage_bytes_received`](rgw/post_usage_bytes_received/) | Bytes received for a browser form upload | 76157 | 18.2.8 19.2.5 20.2.4 | 20.2.5 21.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/radoslist_names_heads_of_delete_markers`](rgw/radoslist_names_heads_of_delete_markers/) | Listing of delete markers | 80916 | 18.2.8 19.2.3 19.2.8 20.2.6 21.2.2 | 17.2.8 18.2.7 19.2.2 19.2.9 | 9 of 9 as expected, 9 by earlier code |
| [`rgw/radoslist_wrong_name_for_underscore_key`](rgw/radoslist_wrong_name_for_underscore_key/) | Listing of keys with an underscore | 80915 | 17.2.8 18.2.8 19.2.8 20.2.6 21.2.0 | 19.2.9 21.2.1 | 7 of 7 as expected, 7 by earlier code |
| [`rgw/ratelimit_set_drops_bucket_attrs`](rgw/ratelimit_set_drops_bucket_attrs/) | Rate limit of a bucket and its other settings | 70115 | 17.2.8 18.2.7 19.2.2 | 18.2.8 19.2.3 20.2.0 | 6 of 6 as expected, 6 by earlier code |
| [`rgw/replication_writes_unowned_bucket`](rgw/replication_writes_unowned_bucket/) | Bucket replication into a bucket of another user | 69972 | 18.2.8 19.2.9 | 20.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/role_delete_not_replicated`](rgw/role_delete_not_replicated/) | Replication of a deleted role | 63755 | 17.2.8 18.2.4 | 18.2.5 19.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/role_list_loops_over_100_roles`](rgw/role_list_loops_over_100_roles/) | Listing of more than 100 RGW roles | 76776 | 20.2.0 20.2.4 | 18.2.8 19.2.8 20.2.5 21.2.0 | 6 of 6 as expected, 6 by earlier code |
| [`rgw/s3select_json_where_crash`](rgw/s3select_json_where_crash/) | S3 Select on JSON without the array in the FROM clause | 62156 | 18.2.0 | 18.2.1 | 2 of 2 as expected, 2 by earlier code |
| [`rgw/secondary_zone_user_keys_invalid`](rgw/secondary_zone_user_keys_invalid/) | Keys of a user created in the secondary zone | 57724 | 17.2.6 | 17.2.7 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/single_part_multipart_read`](rgw/single_part_multipart_read/) | RGW numbered reads of a multipart object that has one part | 66705 | 19.1.0 | 18.2.8 19.1.1 19.2.0 | 4 of 4 as expected |
| [`rgw/slo_head_segment_reads`](rgw/slo_head_segment_reads/) | Swift SLO HEAD reads every segment | 12780, 12920 | 19.2.8 20.2.6 21.2.2 |  | 3 of 3 as expected |
| [`rgw/ssec_multipart_completion`](rgw/ssec_multipart_completion/) | Completing an SSE-C upload with and without a checksum | 79606, 80571, 80570 | 20.2.3 20.2.4 | 20.2.5 21.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/sts_assume_missing_role_by_admin_crashes`](rgw/sts_assume_missing_role_by_admin_crashes/) | AssumeRole of a missing role by an RGW administrator | 75569 | 17.2.8 18.2.8 19.2.6 | 19.2.7 20.2.0 20.2.2 21.2.0 | 7 of 7 as expected |
| [`rgw/sts_web_identity_alg_none_accepted`](rgw/sts_web_identity_alg_none_accepted/) | Unsigned web identity token | 68836 | 17.2.8 18.2.4 19.2.2 | 18.2.5 19.2.3 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/subuser_without_access_changes_bucket_config`](rgw/subuser_without_access_changes_bucket_config/) | Bucket settings and the access of a subuser | 69104 | 17.2.8 18.2.8 | 19.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/suspended_conditional_writes`](rgw/suspended_conditional_writes/) | Conditional writes after suspending bucket versioning | 80325 | 20.2.4 | 20.2.5 21.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/suspended_copy_keeps_olh`](rgw/suspended_copy_keeps_olh/) | Copy in a bucket with suspended versioning | 64340 | 17.2.7 18.2.2 | 17.2.8 18.2.4 | 4 of 4 as expected |
| [`rgw/swift_formpost_container_crash`](rgw/swift_formpost_container_crash/) | RGW Swift form upload to a container | 57802 | 17.2.6 | 17.2.7 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/swift_static_website_index_crash`](rgw/swift_static_website_index_crash/) | Index page of an RGW Swift static website | 56029 | 17.2.3 18.2.2 | 17.2.4 18.2.4 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/sync_lease_lapse`](rgw/sync_lease_lapse/) | RGW data sync after a lease expires during a read | 61171 | 19.2.0 19.2.8 20.2.6 21.2.2 | 18.2.8 | 5 of 5 as expected |
| [`rgw/sync_pipe_priority_ignored`](rgw/sync_pipe_priority_ignored/) | The sync pipe with the highest priority does not decide | 69946 | 19.2.8 20.2.0 20.2.4 20.2.6 21.2.2 |  | 5 of 5 as expected |
| [`rgw/sync_status_ignores_bucket_option`](rgw/sync_status_ignores_bucket_option/) | Sync status of one bucket | 77293 | 17.2.8 18.2.8 19.2.8 20.2.6 21.2.2 | 19.2.9 | 6 of 6 as expected, 6 by earlier code |
| [`rgw/sync_user_mode_ignores_read_permission`](rgw/sync_user_mode_ignores_read_permission/) | A user-mode sync pipe replicates what its user may not read | 82318, 83122, 83123, 83124, 70093 | 20.2.0 20.2.4 20.2.6 21.2.2 | 19.2.8 | 5 of 5 as expected |
| [`rgw/synced_access_keys_become_inactive`](rgw/synced_access_keys_become_inactive/) | Access keys from a Reef master | 68985 | 19.2.0 | 18.2.8 19.2.1 19.2.9 20.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/tag_missing_role_segfault`](rgw/tag_missing_role_segfault/) | TagRole on a missing role by an RGW administrator | 64232 | 17.2.8 18.2.8 | 19.2.0 20.2.0 21.2.0 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/unordered_listing_skips_entries`](rgw/unordered_listing_skips_entries/) | Unordered listing with pending uploads | 59400 | 17.2.7 18.2.4 | 17.2.8 18.2.5 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/upload_part_copy_bad_source_abort`](rgw/upload_part_copy_bad_source_abort/) | RGW UploadPartCopy from a name with a percent sign | 71458 | 17.2.8 18.2.7 19.2.2 | 18.2.8 19.2.3 20.2.0 | 6 of 6 as expected, 6 by earlier code |
| [`rgw/upload_part_copy_skips_source_bucket_policy`](rgw/upload_part_copy_skips_source_bucket_policy/) | Policy of the source bucket in UploadPartCopy | 67590 | 17.2.8 18.2.4 19.2.0 | 18.2.5 19.2.1 | 5 of 5 as expected, 5 by earlier code |
| [`rgw/user_modify_drops_user_policy`](rgw/user_modify_drops_user_policy/) | Inline policy of an RGW user after a change of the user | 63134 | 17.2.8 18.2.4 | 18.2.5 19.2.0 | 4 of 4 as expected, 4 by earlier code |
| [`rgw/user_quota_checked_against_writer_stats`](rgw/user_quota_checked_against_writer_stats/) | User quota of a bucket owner and another writer | 58725 | 17.2.6 | 17.2.7 18.2.0 | 3 of 3 as expected |
| [`rgw/website_root_without_bucket_crash`](rgw/website_root_without_bucket_crash/) | RGW website endpoint without a bucket | 56281 | 17.2.1 | 17.2.3 18.2.0 | 3 of 3 as expected, 3 by earlier code |
| [`rgw/zonegroup_redirect_endpoint`](rgw/zonegroup_redirect_endpoint/) | Redirects across RGW zonegroups | 64983 | 19.2.5 20.2.4 | 18.2.8 20.2.5 21.2.0 | 5 of 5 as expected, 5 by earlier code |

## Observations

### Observations: cephfs

| Experiment | Subject | Ceph Tracker | Versions | Data |
| --- | --- | --- | --- | --- |
| [`cephfs/fscrypt`](cephfs/fscrypt/) | CephFS directory encryption through the kernel and ceph-fuse |  | 19.2.5 20.2.4 21.2.0 | 3 of 3 |

### Observations: rbd

| Experiment | Subject | Ceph Tracker | Versions | Data |
| --- | --- | --- | --- | --- |
| [`rbd/encrypted_clone_flatten`](rbd/encrypted_clone_flatten/) | Flattening and restoring a LUKS2 RBD clone |  | 19.2.5 20.2.4 21.2.0 | 3 of 3 |

### Observations: rgw

| Experiment | Subject | Ceph Tracker | Versions | Data |
| --- | --- | --- | --- | --- |
| [`rgw/kms_failure_modes`](rgw/kms_failure_modes/) | RGW reads and bucket deletion with external Vault keys |  | 19.2.5 20.2.4 21.2.0 | 3 of 3, 3 by earlier code |
| [`rgw/lifecycle_delete_marker`](rgw/lifecycle_delete_marker/) | Lifecycle removal of expired delete markers | 70853 | 20.2.2 20.2.4 | 2 of 2, 2 by earlier code |
