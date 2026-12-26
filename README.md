<p align="center">
  <img src="assets/s3ctl-readme-hero.svg" width="960" alt="s3ctl - no console clicking, no IAM drift. Buckets, versioning, policies and scoped keys from flags, JSON or a CSV batch.">
</p>

<p align="center">
  <a href="https://github.com/netspeedy/s3ctl/actions/workflows/build-and-validate.yml"><img src="https://img.shields.io/github/actions/workflow/status/netspeedy/s3ctl/build-and-validate.yml?branch=main&style=flat-square&label=validate" alt="Validate"></a>
  <a href="https://github.com/netspeedy/s3ctl/actions/workflows/container-image.yml"><img src="https://img.shields.io/github/actions/workflow/status/netspeedy/s3ctl/container-image.yml?branch=main&style=flat-square&label=container" alt="Container"></a>
  <a href="https://github.com/netspeedy/s3ctl/releases"><img src="https://img.shields.io/github/v/release/netspeedy/s3ctl?sort=semver&style=flat-square" alt="Release"></a>
  <a href="https://github.com/netspeedy/homebrew-tap"><img src="https://img.shields.io/badge/Homebrew-tap-FBB040?style=flat-square&logo=homebrew&logoColor=black" alt="Homebrew tap"></a>
  <a href="https://netspeedy.github.io/s3ctl/"><img src="https://img.shields.io/badge/APT-signed%20repo-A81D33?style=flat-square&logo=debian&logoColor=white" alt="APT Repository"></a>
  <a href="https://github.com/netspeedy/s3ctl/pkgs/container/s3ctl"><img src="https://img.shields.io/badge/GHCR-published-2088FF?style=flat-square&logo=github" alt="GHCR"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/netspeedy/s3ctl?style=flat-square&logo=go&logoColor=white&color=00ADD8" alt="Go version from go.mod"></a>
</p>

---

s3ctl creates S3-compatible buckets and gives each one its own access key. For
every bucket it can create the bucket, turn on versioning and apply a bucket
policy, then create an IAM user with an access key and a policy that only allows
access to that one bucket. It works with any S3/IAM-compatible endpoint, and with
OVHcloud Public Cloud Object Storage through the OVHcloud API.

It's a single command with no subcommands. You describe the buckets with flags, a
JSON config or a CSV batch file, and `--dry-run` prints the plan before anything
changes. The same command rotates and re-scopes OVHcloud credentials and deletes
buckets, and it won't empty a bucket unless you pass `--force`. Text output is for
people; `--output json` gives scripts a payload for successes and errors alike.

**Quick links:** [Install](#install) · [Try it](#try-it) · [Docs](https://netspeedy.github.io/s3ctl/) · [CLI reference](https://netspeedy.github.io/s3ctl/reference/cli/) · [OVHcloud](https://netspeedy.github.io/s3ctl/ovhcloud/) · [Examples](examples) · [Releases](https://github.com/netspeedy/s3ctl/releases)

## Install

On macOS or Linux, Homebrew is the easiest route:

```bash
brew install netspeedy/tap/s3ctl
```

> Recent Homebrew won't install from a third-party tap you haven't trusted. If it refuses, run `brew trust netspeedy/tap` once and install again.

Or use the installer script. It installs into a bin directory you own and clears
the macOS quarantine flag, which a manually downloaded binary would otherwise trip
over because the releases aren't notarised yet:

```bash
curl -fsSL https://netspeedy.github.io/s3ctl/install.sh | bash
```

[Installation](https://netspeedy.github.io/s3ctl/installation/) in the docs covers
the signed APT repository for Debian and Ubuntu, pinned versions, release
candidates and the GHCR image.

## Try it

Plan a bucket and its scoped credentials without changing anything:

```bash
s3ctl --bucket app-data --create-scoped-credentials \
  --endpoint https://objects.example.com --dry-run
```

It prints the plan:

```text
S3 Provisioning Result
======================
Resources: 1
Mode: dry-run

Bucket: app-data
Endpoint: https://objects.example.com
Region: us-east-1
Bucket create planned: yes
Versioning requested: no
Encryption requested: no
Bucket policy planned: no
Scoped credentials planned: yes
IAM user: app-data
Credential policy template: bucket-readwrite
Access key ID: (generated on apply)
Secret access key: (generated on apply)
```

Drop `--dry-run` to create the bucket, the IAM user and the key. The secret access
key is printed this once and never again, so store it straight away. s3ctl finds
S3 credentials the same way the AWS CLI does, or you can pass `--profile`. Add
`--output json` when a script is reading the result.

On OVHcloud the same request goes through the Public Cloud API:

```bash
s3ctl --provider ovh --bucket app-data --region UK \
  --ovh-service-name PUBLIC_CLOUD_PROJECT_ID --output json
```

Here `--region` is an OVHcloud Public Cloud region such as `UK`, `GRA`, `BHS`,
`SBG` or `EU-WEST-PAR`, not an AWS-style region like `us-east-1`.

For a first real bucket:

1. Put shared provider settings in `~/.config/s3ctl/config.json`.
2. Run `s3ctl --bucket app-data --dry-run --output json`.
3. Check the endpoint, region and credential scope in the plan.
4. Run `s3ctl --bucket app-data --output json`.
5. Store the returned access key and secret somewhere safe.

## The rest of the lifecycle

Rotation, policy repair and deletion run from the same command:

```bash
# Rotate an existing OVHcloud bucket keypair
s3ctl --provider ovh --bucket app-data --ovh-rotate-credentials --output json

# Re-scope an existing OVHcloud bucket user policy
s3ctl --provider ovh --bucket app-data --ovh-repair-policies --output json

# Delete an empty bucket (preview first with --dry-run)
s3ctl --bucket app-data --delete --dry-run
s3ctl --bucket app-data --delete                 # empty bucket, no --force needed
s3ctl --bucket app-data --delete --force         # non-empty bucket requires --force

# Show the installed version (add --output json for a machine-readable payload)
s3ctl --version
```

Repeat `--bucket` to work on several buckets at once, or pass a CSV file with
`--batch-file`. Flags win over the JSON config, and the config wins over the
built-in defaults, so you can keep shared provider settings in the config and put
anything specific to one run on the command line.
The [docs](https://netspeedy.github.io/s3ctl/) cover batch files, JSON config, the
IAM permissions s3ctl needs and the JSON output, and the
[CLI reference](https://netspeedy.github.io/s3ctl/reference/cli/) lists every flag.

## Policy templates

There are two sets of templates. Bucket policy templates are attached to the bucket
itself and only apply to the S3 provider. Scoped-credential templates are attached
to the IAM or OVHcloud user that `--create-scoped-credentials` creates.

Bucket policy templates (`--bucket-policy-template`):

| Template | Coverage |
| --- | --- |
| `deny-insecure-transport` | Denies all S3 actions against the bucket and objects when requests do not use secure transport. |
| `public-read` | Allows public `s3:GetObject` access to objects in the bucket. |

Scoped-credential templates (`--credential-policy-template`, default `bucket-readwrite`):

| Template | Coverage |
| --- | --- |
| `bucket-readonly` | Bucket location lookup, bucket listing, and object reads for one bucket. |
| `bucket-readwrite` | Bucket location lookup, listing, object reads, writes, deletes, and multipart uploads for one bucket. |
| `bucket-admin` | All S3 actions against one bucket and its objects. |

<details>
<summary><strong>Common flags</strong></summary>

s3ctl has over 40 flags. These are the ones you'll use most; `s3ctl --help-full`
lists every flag, template and CSV field.

| Flag | Purpose |
| --- | --- |
| `--provider s3\|ovh` | Provider to target; defaults to `s3` |
| `--bucket` | Bucket name; repeat for many, or use `--batch-file` for CSV |
| `--config` / `-c` | Path to a JSON config file |
| `--endpoint` / `--region` | S3 endpoint and region |
| `--create-scoped-credentials` | Create an IAM/OVH user and access key scoped to each bucket |
| `--credential-policy-template` | Scoped-credential template (default `bucket-readwrite`) |
| `--bucket-policy-template` / `--bucket-policy-file` | Built-in or custom bucket policy |
| `--enable-versioning` | Enable bucket versioning after creation |
| `--delete` | Delete buckets instead of creating them (`--force` for non-empty) |
| `--ovh-rotate-credentials` | Rotate OVHcloud S3 keypairs (OVHcloud only) |
| `--ovh-repair-policies` | Re-apply scoped OVHcloud user policies (OVHcloud only) |
| `--ovh-shared-user NAME=ROLE` | Add every bucket to a shared `mirror-writer`, `read-only` or `list-only` user (OVHcloud only) |
| `--dry-run` | Show the planned actions without making changes |
| `--output text\|json` | Output format; defaults to `text` |
| `--timeout` | Overall operation timeout; defaults to `10m` |
| `--version` | Print version information |
| `--help` / `--help-full` | Short reference / complete flag, template, and CSV reference |

</details>

## OVHcloud

`--provider ovh` creates OVHcloud Object Storage through the Public Cloud API.
OVHcloud calls buckets "containers", but s3ctl keeps calling them buckets because
the credentials it hands back are S3-compatible.

For each bucket, s3ctl creates one Public Cloud user and one S3 credential pair,
creates the container in `--region` and attaches the user to it with the matching
container profile (`readWrite` by default). Then it imports an OVHcloud S3 user
policy scoped to that bucket, which also stops the user listing every bucket in
the project. JSON output reports that policy as `scoped_access_policy_applied`.
s3ctl doesn't use bucket policies on OVHcloud; container profiles and S3 user
policies control access there instead.

It needs these settings:

- `provider`: `ovh`
- `ovh_service_name`: the Public Cloud project ID/service name
- one OVHcloud auth mode: OAuth2 service account credentials, an access token,
  classic OVH API application credentials, or standard go-ovh client discovery
  such as `ovh.conf`
- `region`: an OVHcloud Public Cloud/Object Storage region such as `UK`, `GRA`,
  `BHS`, `SBG`, or `EU-WEST-PAR`

The [OVHcloud docs](https://netspeedy.github.io/s3ctl/ovhcloud/) cover OAuth2 service
account setup, the least-privilege IAM actions, storage policy roles, credential
rotation, policy repair and bucket deletion.

### Shared users

When one key has to reach many buckets, such as a backup mirror's, name shared users
instead. A `mirror-writer` can list, read, write and delete objects in its buckets but
can't change their settings; on OVHcloud that includes deleting old versions, so
versioning doesn't protect you from a leaked writer key. A `read-only` user can list
and read them, which is what a restore needs, and a `list-only` user can only list
them. Every bucket in the run is versioned and gets two lifecycle rules, one that
expires noncurrent versions and one that aborts unfinished multipart uploads, and each
shared user's policy gains the run's buckets. Add `--ovh-object-lock` to create the
buckets with Object Lock on and no default retention, so a retention can be enforced
later without moving the data. With the users kept in `mirror.json`, adding a bucket to
both is one command:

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

Running it again changes nothing, and a bucket is never taken out of a policy. In this
mode `--dry-run` reads the project to show exactly what would change, so it needs your
OVHcloud credentials. [Shared users](https://netspeedy.github.io/s3ctl/ovhcloud/shared-users/)
in the docs covers the config, the extra IAM actions and when s3ctl refuses a run.

## Container

Build locally:

```bash
make docker-build
docker run --rm s3ctl:dev
```

Use the published image:

```bash
docker run --rm ghcr.io/netspeedy/s3ctl:latest
```

Run against the bundled examples from the host:

```bash
docker run --rm \
  -v "$PWD/examples:/examples:ro" \
  ghcr.io/netspeedy/s3ctl:latest \
  --config /examples/aws/s3ctl.json \
  --dry-run \
  --output json
```

## Releases

Each stable release ships Linux and macOS archives, Debian packages, signed
checksums and a GHCR image. Homebrew and the APT repository only get stable
releases, never release candidates.

## Development

Build and run it locally:

```bash
make build
./dist/s3ctl --help
```

Run these before you open a pull request:

```bash
make lint-install
make fmt-check
make lint
make vet
make test
make build
```

`gofmt` sets the baseline, and the pinned `golangci-lint` adds `gofumpt`,
`goimports`, `staticcheck`, `errcheck` and `revive` on top. To format the code and
build the release artifacts:

```bash
make fmt
make build-release
```

The docs site is Astro and Starlight, with its pages in `website/src/content/docs`.
`make website-dev` serves it with live reload, and
[website/README.md](website/README.md) explains the folder. If you've changed the
site, build it and check the output, which covers every page, icon and internal link:

```bash
make website-install
make website-build
make website-check
make website-capture
```

`website-capture` saves desktop and phone screenshots in both themes to
`website/.captures/`. If you add or remove a flag, update the CLI reference page
too, or a Go test fails.

Issues and pull requests are welcome.

## License

Copyright © 2026 [Simon Oakes](https://github.com/soakes). Released under the
[MIT License](LICENSE).

`s3ctl` is an unofficial community tool and is not affiliated with, endorsed by,
or sponsored by AWS, Amazon S3, or OVHcloud.
