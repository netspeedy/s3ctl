---
title: Object Lock
description: Create OVHcloud buckets with Object Lock on, then set or remove their default retention when you're ready to enforce it.
---

Object Lock stops a bucket deleting or overwriting object versions until their retention ends.
OVHcloud only turns it on when it creates a bucket, so s3ctl can create buckets with it on and no
default retention. Nothing is locked, and the bucket behaves like any other versioned bucket, but
you can enforce a retention later without moving the data to a new bucket.

## Create buckets with Object Lock

Add `--ovh-object-lock`, or `"ovh_object_lock": true` in the config:

```bash
s3ctl --config mirror.json --ovh-object-lock --bucket app-backups --dry-run
```

New buckets are created versioned, with Object Lock on and no default retention. Without
`--ovh-shared-user`, add `--enable-versioning` too, because Object Lock needs versioning.

An existing bucket keeps what it has. One without Object Lock is named in the output and left
without it, and the rest of the run goes ahead:

```text
Warning: bucket legacy-data has no Object Lock, which OVHcloud only turns on when it creates a bucket, so it stays without it
```

## Set a default retention

`--ovh-default-retention` sets the default retention of existing buckets that have Object Lock.
Every object version written after that is locked for the number of days you give:

```bash
s3ctl --provider ovh --bucket app-backups \
  --ovh-default-retention governance --ovh-default-retention-days 30 --dry-run
```

| Mode | What it means |
| --- | --- |
| `governance` | A locked version can't be deleted and its retention can't be shortened, except by a user allowed `s3:BypassGovernanceRetention` who asks to bypass it. s3ctl's policies deny that action to every role but `admin`. |
| `compliance` | Nobody can delete a locked version or shorten its retention until it ends, and that can't be undone. |

A real run that sets `compliance` also needs `--ovh-confirm-compliance`. Check the plan with
`--dry-run` first, which doesn't need it. The retention flags have no config keys, so a config file
can't set a retention.

s3ctl reads every bucket before it changes any, and refuses the run if one of them has no Object
Lock.

## Remove it

```bash
s3ctl --provider ovh --bucket app-backups --ovh-default-retention none
```

New object versions are no longer locked. Versions written while the retention was set stay locked
until their own retention ends.
