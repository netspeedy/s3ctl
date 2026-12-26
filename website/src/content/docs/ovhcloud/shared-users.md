---
title: Shared users
description: Give one OVHcloud user access to many buckets, for a backup mirror, a restore or a check that lists them, with versioning and lifecycle rules on every bucket.
---

By default each bucket gets a user and key of its own. Some jobs need one key that reaches many
buckets instead: a mirror that copies a whole set of backups into OVHcloud, a morning check that
lists them to see that last night's backups arrived, or a restore that reads them back.
`--ovh-shared-user` makes those users, and every run adds its buckets to their policies.

A shared user has one of three roles:

| Role | What it can do in its buckets |
| --- | --- |
| `mirror-writer` | List, read, write and delete objects, and abort and list multipart uploads. A delete leaves the old version behind, but the key can also delete a version by naming it. |
| `read-only` | List and read objects and find the bucket's location, which is all a restore needs. It can't write, delete or list old versions. |
| `list-only` | List objects and find the bucket's location. It can't read or write anything. |

Everything else is denied explicitly, on every bucket: changing versioning, lifecycle rules,
object lock, retention or ACLs, creating or deleting buckets, and listing every bucket in the
project. `--dry-run --output json` prints the exact policy each user would get, under `policy`.

On OVHcloud a key that may delete objects may also delete their versions: its user policies have
no separate permission for that. So versioning keeps whatever the mirror deletes, including what it
deletes after a source bucket is emptied by mistake, for as long as noncurrent versions are kept.
It doesn't protect against a leaked `mirror-writer` key. To create the buckets with
[Object Lock](/s3ctl/ovhcloud/object-lock/) on, ready for a retention you enforce later, add
`"ovh_object_lock": true` to the config.

## Set the users up

Keep the shared users and the region in a config file, with your OVHcloud credentials as in the
rest of this guide:

```json
{
  "provider": "ovh",
  "region": "UK",
  "ovh_service_name": "PUBLIC_CLOUD_PROJECT_ID",
  "ovh_encrypt_data": true,
  "ovh_shared_users": {
    "offsite-mirror": "mirror-writer",
    "backup-check": "list-only"
  }
}
```

Then name the buckets, here one new and one that already exists, and look at the plan:

```bash
s3ctl --config mirror.json --bucket app-backups --bucket db-backups --dry-run
```

```text
S3 Provisioning Result
======================
Resources: 2
Config file: mirror.json
Mode: dry-run

Bucket: app-backups
Endpoint: https://s3.uk.io.cloud.ovh.net
Region: UK
Owner user ID: (generated on apply)
Noncurrent versions kept for: 30 days
Incomplete multipart uploads kept for: 1 day
Change planned: create user app-backups to own the bucket, with no access key
Change planned: create the bucket with versioning on
Change planned: add lifecycle rule s3ctl-expire-noncurrent-versions: noncurrent versions expire after 30 days
Change planned: add lifecycle rule s3ctl-abort-incomplete-multipart-uploads: incomplete multipart uploads abort after 1 day

Bucket: db-backups
Endpoint: https://s3.uk.io.cloud.ovh.net
Region: UK
Owner user ID: 990001
Noncurrent versions kept for: 30 days
Incomplete multipart uploads kept for: 1 day
Change planned: turn on versioning
Change planned: add lifecycle rule s3ctl-expire-noncurrent-versions: noncurrent versions expire after 30 days
Change planned: add lifecycle rule s3ctl-abort-incomplete-multipart-uploads: incomplete multipart uploads abort after 1 day

Shared user: backup-check
Role: list-only
User ID: (generated on apply)
Buckets in its policy: 2
Change planned: create the user
Change planned: give it a list-only policy for 2 buckets
Change planned: create an access key
Access key ID: (generated on apply)
Secret access key: (generated on apply)

Shared user: offsite-mirror
Role: mirror-writer
User ID: (generated on apply)
Buckets in its policy: 2
Change planned: create the user
Change planned: give it a mirror-writer policy for 2 buckets
Change planned: create an access key
Access key ID: (generated on apply)
Secret access key: (generated on apply)
```

Drop `--dry-run` to make the changes. Each new user's secret access key is printed this once, so
store it straight away. Creating a bucket waits for its owner user to be ready, so a first run over
dozens of buckets can outlast the default `--timeout` of 10 minutes; give it `--timeout 30m`. For a long list of buckets, put them in a
[batch file](/s3ctl/guides/batch-provisioning/) or under `buckets` in the config.

To set up only one of the users, pass it on the command line instead of keeping both in the config:

```bash
s3ctl --config ovh.json --ovh-shared-user offsite-mirror=mirror-writer --batch-file mirror-buckets.csv
s3ctl --config ovh.json --ovh-shared-user backup-check=list-only --batch-file mirror-buckets.csv
```

## Add a bucket

Run the same command with the new bucket. s3ctl creates it and adds it to both policies, and leaves
the buckets already there alone:

```bash
s3ctl --config mirror.json --bucket logs-archive --dry-run
```

```text
S3 Provisioning Result
======================
Resources: 1
Config file: mirror.json
Mode: dry-run

Bucket: logs-archive
Endpoint: https://s3.uk.io.cloud.ovh.net
Region: UK
Owner user ID: (generated on apply)
Noncurrent versions kept for: 30 days
Incomplete multipart uploads kept for: 1 day
Change planned: create user logs-archive to own the bucket, with no access key
Change planned: create the bucket with versioning on
Change planned: add lifecycle rule s3ctl-expire-noncurrent-versions: noncurrent versions expire after 30 days
Change planned: add lifecycle rule s3ctl-abort-incomplete-multipart-uploads: incomplete multipart uploads abort after 1 day

Shared user: backup-check
Role: list-only
User ID: 990003
Buckets in its policy: 3
Change planned: add 1 bucket to its policy: logs-archive

Shared user: offsite-mirror
Role: mirror-writer
User ID: 990004
Buckets in its policy: 3
Change planned: add 1 bucket to its policy: logs-archive
```

## What every run does

For each bucket, s3ctl creates it if it's missing, turns versioning on, and makes sure it has two
lifecycle rules: `s3ctl-expire-noncurrent-versions` removes an object version once it has been
noncurrent for `--noncurrent-version-expiration-days` (30 by default), and
`s3ctl-abort-incomplete-multipart-uploads` aborts an unfinished multipart upload after
`--abort-incomplete-multipart-days` (1 by default). Lifecycle rules with other IDs are kept as they
are. A new bucket is owned by a user of its own with no access key, because OVHcloud gives a
bucket's owner full control whatever its policy says. OVHcloud makes a key for the owner as it
creates the bucket, so s3ctl deletes it straight away and lists it among the changes. An existing
bucket keeps its owner and the owner's keys.

Then each shared user's policy gains the run's buckets. A bucket is never taken out of a policy, so
naming one bucket doesn't shrink a user to that bucket. A user that already exists keeps its keys;
s3ctl only creates one if the user has none, so to replace a shared user's key, delete the old key
in OVHcloud and run s3ctl again. Keys are created after every other change has gone through, and if
one fails, the keys that run created are deleted again, so no secret is made without being shown.

A second run with the same buckets changes nothing, and its output says `Changes made: none` for
each bucket and user. `--output json` adds `"changed": false`, which is easy to test in a script.

`--dry-run` reads the project to work out the plan, so it needs your OVHcloud credentials, but it
never writes. Everything is read and checked before the first change, so when s3ctl refuses a run,
it has changed nothing.

## When s3ctl refuses

s3ctl stops, without changing anything, when:

- an existing bucket's owner isn't a user dedicated to that bucket, or is one of the shared users;
- a shared user's current policy wasn't written by s3ctl, or was written for another role;
- more than one user has the shared user's name as its description;
- a bucket to create doesn't exist but a user named after it still has an access key, which would
  otherwise own the new bucket;
- a shared user has the same name as a bucket in the run.

`--ovh-shared-user` can't be combined with `--delete`, `--ovh-rotate-credentials` or
`--ovh-repair-policies`. To delete a bucket, run `--delete` as usual; it stays named in the shared
users' policies, which does no harm.

## Permissions and limits

Besides the actions in [OAuth2 and IAM setup](/s3ctl/ovhcloud/oauth2-and-iam/#grant-it-access-to-the-project),
the service account needs `publicCloudProject:apiovh:user/policy/get`,
`publicCloudProject:apiovh:region/storage/lifecycle/get` and
`publicCloudProject:apiovh:region/storage/lifecycle/edit`.
