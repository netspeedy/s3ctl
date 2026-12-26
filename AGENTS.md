# Repository Guidelines

## Project Structure & Ownership

- Keep the executable entrypoint in `cmd/s3ctl/`.
- Keep application logic under `internal/`; avoid adding new top-level Go
  packages at the repository root.
- Keep first-party automation, packaging, and release assets at the root,
  under `.github/`, `scripts/`, `examples/`, and `website/`.
- Treat `website/` as a first-party release surface, not a
  throwaway demo. It is the s3ctl documentation, built with Astro and
  Starlight; the pages are Markdown and MDX in `website/src/content/docs`.
- User-facing documentation lives in the site, not in `docs/`. The files in
  `docs/` are pointers kept so old links still land somewhere; don't add guides
  there.
- When CLI behavior, flags, defaults, output or errors change, update the
  matching site pages in the same change. `TestCLIReferenceCoversEveryFlag` in
  `internal/cli` fails when a flag is added or removed without updating
  `website/src/content/docs/reference/cli.mdx`.
- The mark, the README banner, the social cards and the site's icons all come
  from `scripts/readme/build_readme_hero.py` via `make readme-hero`. Change the
  generator, not the generated files. It needs `uv` and Chrome or Chromium. If
  the headline's words change, measure them again with
  `uv run scripts/readme/measure_headline.py` and update `ADVANCE` in the
  generator. GitHub has no API for social previews, so the owner uploads
  `assets/s3ctl-social-card.png` by hand in the repository settings.
- Each sidebar group has its own colour and icon, and each header tab owns
  some of the groups and shows only those in its sidebar. Both are in
  `website/src/lib/sections.ts`, matched to the sidebar in
  `website/astro.config.mjs` by label, so adding or renaming a group means
  updating `sections` and `tabs` there.
- The site's components and styles are shared with the other netspeedy docs
  sites, so their classes, custom properties and elements use the neutral
  `ns-` prefix and they don't name s3ctl. What's particular to s3ctl (its
  name, description, links, footer columns and the home page's directory
  line) lives in `website/src/lib/site.ts`, and the pages written for s3ctl
  are `HomeTop.astro`, `InstallTabs.astro` and `src/pages/404.astro`. Keep it
  that way, so a change to a shared file can be copied to the other sites as
  it is.
- The docs are versioned by release line. Only the latest line lives in
  `website/src/content/docs`; never copy pages into per-version folders. Keep
  page links root-relative (`/s3ctl/...`): archived builds rewrite them into
  their own line.
- When the first release of a new line is published, Release Assets finds the
  commit just before the line started (`scripts/release/docs-archive-commit.sh`),
  builds the site from it with `SITE_ARCHIVE=vX.Y` and attaches the result to
  the old line's last release as `s3ctl-docs-vX.Y.tar.gz`. v0.8 is the first
  archived line; earlier lines can't build under their own path.
- Deploy Pages Site runs on every push to `main`, when a release is published
  and after each successful Release Assets run. It resolves the latest release
  and the APT signing key and passes them to the build in `SITE_METADATA_FILE`
  (also published as `website-metadata.json`), so the pages carry the real
  version and key fingerprint; local and pull request builds fall back to the
  newest local tag and leave the fingerprint out. It unpacks every docs archive
  under `/s3ctl/vX.Y/` before `make website-check` and lists them in
  `versions.json`, which archived lines read when they load, so their version
  menus include lines released after them.
- A docs archive that fails to build doesn't fail the release; the Release
  Assets summary says so. To rebuild one by hand, build the commit the script
  prints with the line set and upload it to the line's last release. Without
  `SITE_METADATA_FILE` the pages leave out the APT fingerprint; the docs-archive
  job in `.github/workflows/release-assets.yml` shows how it writes that file.
  ```bash
  git checkout "$(bash scripts/release/docs-archive-commit.sh v0.8.38 v0.9.0)"
  SITE_ARCHIVE=v0.8 make website-build
  SITE_ARCHIVE=v0.8 make website-check
  tar -C website/dist -czf s3ctl-docs-v0.8.tar.gz .
  gh release upload v0.8.38 s3ctl-docs-v0.8.tar.gz --clobber
  ```
- `astro build --force` starts every build from a fresh content cache (it logs
  "data store cleared"). Astro doesn't notice edits to the Markdown plugins in
  `website/src/lib`, so keep the flag.
- Workflows set up Node 22 with `check-latest: true`, since a runner's cached
  Node can be older than Astro's minimum (`engines` in `website/package.json`).
- Keep the website out of `.github/`. Dependabot stopped being able to open npm
  pull requests for manifests under `.github/` in June 2026 (its create-PR call
  is rejected as "invalid or unauthorized changes"), which is why it lives at
  the root.

## Build, Lint, and Test Commands

- Install the pinned lint tool once per machine:
  ```bash
  make lint-install
  ```
- Format Go code:
  ```bash
  make fmt
  ```
- Check baseline formatting:
  ```bash
  make fmt-check
  ```
- Run the pinned lint suite:
  ```bash
  make lint
  ```
- Apply available lint fixes:
  ```bash
  make lint-fix
  ```
- Run static validation:
  ```bash
  make vet
  ```
- Run tests:
  ```bash
  make test
  ```
- Build the local binary:
  ```bash
  make build
  ```
- Lint shell scripts:
  ```bash
  shellcheck scripts/*.sh scripts/*/*.sh
  ```
- Build the docs site, then validate the built output (pages, search index,
  icons, share card, every internal link and whether the svgo override in
  `website/package.json` is still needed). The check reads `website/dist`, so
  it always runs after the build:
  ```bash
  make website-install
  make website-build
  make website-check
  ```
- When `make website-check` says the svgo override can go or holds svgo back,
  remove or update it in the same pull request as the svgo bump, usually
  Dependabot's, with a freshly written `website/package-lock.json`. Never
  remove it on its own while svgo still wants the old css-what major, which
  would bring the unpatched css-what back.
- Drive the site in headless Chrome: the theme controls, the header and its
  tabs, the version menu and an archived line. It builds its own latest and
  archived copies under `website/.test/`, so it needs no release metadata. It
  reads the site root, the tabs and the pages from the build, so it works on any
  project's site:
  ```bash
  make website-test
  ```
- Screenshot the built site in both themes at desktop and phone widths:
  ```bash
  make website-capture
  ```
- Serve the site with live reload while editing pages with `make website-dev`.
  When Astro detects an agent it starts the server in the background and returns,
  so stop it afterwards with `cd website && npx astro dev stop`. Search only
  works in a build, because Pagefind indexes the finished pages.
  `website/README.md` covers the folder and its targets for contributors; keep
  it in step when they change. How the site is published belongs here, not
  there.

## Go Style & Quality Rules

- Always use `gofmt` at minimum; prefer the pinned `golangci-lint` toolchain so
  `gofumpt`, `goimports`, `staticcheck`, `errcheck`, and `revive` are applied
  consistently.
- Favor clear, operator-facing errors that preserve the failing path,
  operation, or target resource.
- Keep exported APIs and package-level behavior documented when lint rules
  require it.
- Prefer small helpers and focused structs over large generic utility layers.
- Keep CLI help, examples, and configuration names polished and ready to copy
  into production workflows.
- Do not add new `S3CTL_*` configuration variables. Prefer CLI flags and JSON
  config for `s3ctl` settings, while leaving standard AWS/go-ovh credential
  discovery to the upstream SDK clients.

## Workflow & Security Rules

- Workflows that commit or tag do so as `netspeedy[bot]`
  (`372500979+netspeedy[bot]@users.noreply.github.com`), the netspeedy GitHub
  App, with a token each job mints from the App's key in the step before it's
  used; never as `github-actions[bot]`. Only the toolchain refresh, which
  commits and opens its PR with `GITHUB_TOKEN`, is `github-actions[bot]`'s, on
  its branch and in its squash on `main`. `automated-only.sh` trusts both, and
  netspeedybot's, which older commits carry, so nobody uses the App's key by
  hand.
- Treat workflow changes as security-sensitive. Keep GitHub Actions permissions
  least-privilege and scoped to the jobs that need them.
- Pull requests should validate code and packaging without gaining access to
  signing or publish credentials.
- Docker Hub refuses GitHub's runners often enough to break CI, so both
  Container Image jobs start with the "Use the Docker Hub mirror" step, before
  QEMU and Buildx. It points dockerd at `DOCKER_HUB_MIRROR` (mirror.gcr.io, in
  the workflow's `env`) and logs out of Docker Hub, and setup-buildx takes its
  `buildkitd-config` output so BuildKit uses the mirror for the base images.
  Anything the mirror can't serve still comes from Docker Hub, and an empty
  `DOCKER_HUB_MIRROR` turns the step off. Give any new job that pulls from
  Docker Hub the same step, unchanged.
- The image carries the full OCI label set. The Dockerfile sets title,
  description, vendor, licences, source and url (the Pages site), and the
  workflow passes only version, revision and created, as build arguments. Don't
  hand `docker/metadata-action`'s labels to the build again: they override the
  Dockerfile's with the GitHub repository's description and URL. Before pushing,
  Container Image builds the image once for the runner and copies its
  `org.opencontainers.image.*` labels into `index:` and `manifest:` annotations,
  so the index and each platform's manifest carry the same set. After the push,
  `scripts/release/check-image.sh` inspects the image by digest and fails the
  run unless it lists `linux/amd64` and `linux/arm64`, every label is present
  and non-empty on both, version and revision are the release tag and its
  commit, and the index and manifest annotations match the labels. Automated
  Release Candidate waits on that run, and Promote Release Candidate runs the
  same check on the candidate's image, against the candidate's tag and commit,
  before it tags stable. When the candidate's image isn't published yet, it first waits for the
  candidate's Container Image run, so a promotion started as the candidate is
  tagged waits rather than fails. The publish job builds with the release tag as the
  version, so the label always matches the tag the image is pushed as. Both take
  the script from the workflow's own commit. Don't replay a tag older than
  v0.8.59: the check runs only after the push, so the replay rebuilds that
  release from its own Dockerfile, which has no vendor label, and retags it
  (`latest` too, for a stable tag) with fewer labels than its image has now
  before the run fails. The script is byte-identical to the copies in the other
  netspeedy image repositories; change them together.
- If workflow behavior changes, update the matching notes in this file in the
  same change, and the README or the site when users see the difference.
- Build and Validate and Container Image skip jobs for changes confined to
  `website/`, `docs/`, `assets/`, `LICENSE` and root Markdown: no lint and no
  image build, and Quality runs only when the site changed, because the Go
  tests read its CLI reference page. Both workflows still succeed, so
  auto-merge and the release candidate flow treat the change as validated. On
  `main` the change is measured from the last commit Build and Validate passed
  on, not the previous push, so a cancelled run can't let code through
  untested. Tags and manual dispatches run everything. If the binary, the
  packages, the lint or the image ever read a file under one of those paths,
  take it off the list in both workflows.
- The Homebrew formula is `Formula/s3ctl.rb` in `netspeedy/homebrew-tap`,
  maintained by hand there. The Publish Homebrew Formula workflow only updates
  its version, urls and sha256s on each stable release, so dependency or
  install changes are made in the tap. It commits that change to the tap
  through GitHub's `createCommitOnBranch` (`scripts/release/github-commit.sh`,
  taken from the workflow's own commit), never `git push`, so GitHub signs it
  as netspeedy[bot]'s. Each stable release also updates the
  signed APT repository.
- The `release` Environment holds the publishing secrets, and only `main` and
  `v*` tags can use it: `NETSPEEDY_APP_PRIVATE_KEY`, and `APT_SIGNING_KEY`,
  the APT key `3766B38A6B0F6B7149D1DB5A5C3815B3C38A4FF1`, which Deploy Pages
  Site and Release Assets pin by fingerprint and refuse to sign without. Each
  release job that names it first checks for `RELEASE_ENV_PROBE`, which only
  the Environment holds; the merge sweep's jobs take it for the App's key and
  stop at their mint step without it.
- Until 31 March 2027 Deploy Pages Site also signs `Release` and `InRelease`
  with the old key, `7E6A3D7736C6E57316AC2920418B37C1CF4653F1`, from the
  `APT_GPG_PRIVATE_KEY` repository secret, publishes both keys in the keyring
  and checks that each signature verifies on its own, so machines that only
  trust the old key keep updating. After that date, merge the
  `ci/drop-old-apt-key` branch's pull request and delete the
  `APT_GPG_PRIVATE_KEY` repository secret. `APT_GPG_KEY_ID`, which nothing
  read, was deleted on 25 December 2026.
- Dependabot checks daily. Go modules are titled `deps:` and Dockerfile images
  `container:`, so they cut a release and reach stable without anyone promoting
  them; the site's npm updates are `chore:`, so a site bump never ships a new
  binary. The AWS SDK for Go v2 modules are grouped into one pull request so
  shared `go.mod` and `go.sum` changes don't queue up as conflicting PRs.
- Automation Auto Merge runs after each successful Build and Validate and daily
  at 05:00 UTC. It merges only open, clean Dependabot and first-party automation
  PRs whose current head passed validation, and the daily sweep also wants a
  green Container Image run, since Build and Validate doesn't build the image.
  Every PR is squashed, the toolchain refresh's included, which lands on `main`
  as `github-actions[bot]`'s because `GITHUB_TOKEN` opens it. A squash makes a
  person's commit on a bot's branch the bot's, so before approving, the sweep
  runs `automated-only.sh --commit` on every commit the PR adds over `main`
  (`scripts/release/automated-pr.sh`); if any fails, the PR is skipped for a
  person to merge, and the log and summary name the commit and why.
  Anything else that needs a person (a pull request whose newest validation
  run for its head failed, timed out or was cancelled, with none passing or
  still going; a check that can't run because GitHub doesn't list or serve
  the commits or gives no verdict on one; a merge or approval GitHub refuses;
  or a run that fails) goes in the issue "The merge
  sweep needs attention", which the run's last step opens or adds to
  (`scripts/release/automated-pr-issue.sh`) and which closes itself once every
  pull request it names has merged, been closed or gone through a run cleanly.
  When GitHub refuses a merge, it reads the PR back: one still mergeable at the
  validated head is retried once, one that now conflicts or whose head moved is
  left for its next run, and anything else fails the run.
- On its daily run and when dispatched, Automation Auto Merge then merges
  `main` into each open Dependabot pull request that has fallen behind it
  (`scripts/release/refresh-stale.sh` and `refresh-from-main.sh`,
  byte-identical to cctx's and access's copies). Dependabot rebases only on a
  conflict, so without this a pull request that failed against an older `main`
  never runs its checks again. The merge goes through GitHub's merge API with
  the App's token: GitHub signs it as netspeedy[bot]'s, so the
  per-commit check accepts it, and its push starts Build and Validate and
  Container Image on the branch. Its message carries `[dependabot skip]` so
  Dependabot keeps managing the branch. The job waits for the merge job, so it
  never moves a head that job is merging.
- Refresh Build Tooling Pins opens its PR with `GITHUB_TOKEN`, so its
  `pull_request` workflows don't start. It dispatches Build and Validate and a
  validation-only Container Image build on its branch instead, and the daily
  sweep merges it once both pass on the PR head. It's titled `build:` when it
  moves the Go toolchain in `go.mod` or the build image in `Dockerfile`, so a
  Go point release ships like any other dependency update, and `chore:` when
  only the `golangci-lint` pin changed. `scripts/release/open-automation-pr.sh`
  has GitHub make its commit (`github-commit.sh`) on a scratch branch and then
  moves `automation/refresh-go-toolchain` to it, so the commit is signed and
  passes the sweep's check.
- Treat destructive storage operations as security-sensitive. Keep object
  removal guarded by explicit confirmation, allow unforced bucket deletes only
  after proving the bucket is empty, preserve dry-run behavior, and verify
  provider ownership assumptions before deleting credentials or users.
- `--ovh-shared-user` (`internal/cli/ovh_shared.go`) reads and checks every
  bucket and shared user with GETs before it writes anything, so a refused run
  changes nothing and `--dry-run` is the same plan; keep that split. It only
  ever adds buckets to a shared user's policy. New buckets get a keyless owner
  of their own, because OVHcloud lets a bucket's owner past its own policy.
- OVHcloud makes an access key for a new bucket's owner as it creates the
  bucket, so both OVH create paths delete every key on that owner straight
  afterwards (`deleteOVHNewOwnerKeys`). Only call it for an owner the run just
  created or found keyless; existing buckets' owners and keys are left alone.
- OVHcloud answers 400 to a user policy that names an action outside its
  schema, so every policy s3ctl imports is checked against
  `ovhUserPolicyActions` (`internal/cli/ovh_policy_actions.go`) before the
  first write. `s3:DeleteObjectVersion` isn't in it, and on OVHcloud a key
  allowed `s3:DeleteObject` can delete versions whatever the policy denies, so
  don't add a deny for it. `TestEveryOVHUserPolicyUsesOnlyActionsOVHAccepts`
  fails when a policy gains an action OVHcloud refuses.
- OVHcloud only turns Object Lock on when it creates a bucket (an update that
  tries answers 409), and an update whose `objectLock` leaves out `rule`
  removes the default retention. `--ovh-default-retention` and its days and
  `--ovh-confirm-compliance` deliberately have no config keys, and a real
  compliance run needs the confirmation in validation and again in
  `setOVHDefaultRetention`; `ovh_object_lock_test.go` holds both, the refusal
  of a bucket without Object Lock and the exact update bodies.
- `internal/cli/main_test.go` replaces the real OVHcloud and S3 clients for
  every test, so no test can reach the account a developer's default config
  points at. A test that needs a client installs a fake, as
  `ovh_shared_test.go`'s `fakeOVHProject` does.

## Testing Expectations

- Minimum validation for Go code changes:
  ```bash
  make fmt-check
  make lint
  make vet
  make test
  make build
  ```
- If you change shell scripts, also run:
  ```bash
  bash -n scripts/*.sh scripts/*/*.sh
  shellcheck scripts/*.sh scripts/*/*.sh
  ```
- If you change the website, run `make website-build`, `make website-check` and
  `make website-test`, and look at `make website-capture` output for layout
  changes. If you change
  release automation, run the matching local validation that exercises those
  paths before considering the change complete.
- If you change release tagging, release notes, or publish workflows, also run:
  ```bash
  bash -n scripts/*.sh scripts/*/*.sh
  bash scripts/release/next-release.sh
  bash scripts/release/generate-release-notes.sh "$(git describe --tags --abbrev=0 2>/dev/null || true)" HEAD /tmp/s3ctl-release-notes.md
  ```

## Commit & PR Rules

- Do not create commits unless the user explicitly asks for a commit in the
  current turn.
- Prefer conventional commit subjects such as `feat:`, `fix:`, `docs:`, `ci:`,
  `deps:`, `chore:`, or `test:`.
- `feat:`, `fix:`, `perf:`, `revert:`, `deps:`, `container:`, `build:`,
  `packaging:` and `release:` commits cut releases, and so do breaking changes
  (`scripts/release/next-release.sh` decides); `docs:`, `ci:`, `chore:` and
  `test:` don't. Every validated release-bearing push to `main` tags a release
  candidate, like `v1.2.3-rc.1`, and waits for its archives, packages and image
  to publish. If every release-bearing commit since the last stable tag came
  from Dependabot, Renovate or this repository's workflows, Automated Release
  Candidate then promotes the same commit to stable; otherwise the candidate
  waits until someone runs `Promote Release Candidate`.
  `scripts/release/automated-only.sh` decides, and it counts a commit as a
  bot's only when GitHub signed it as well as named it: the author email (not
  the name, which comes from a profile anyone can edit) is one it lists,
  GitHub's commits API reports the commit verified, and GitHub's `web-flow`
  committed it, as on a squash merge. Anyone who can push can type a bot's
  email into a commit, so the email alone proves nothing. The script asks
  GitHub through `gh`, so its step needs `GH_TOKEN`, and a commit it gets no
  answer about counts as a person's. It's byte-identical to the copies in the
  other netspeedy release repositories; change them together. While a
  candidate waits, every validated push to `main` tags the next one, docs-only
  pushes included. That's expected.
- Pull requests are squash-merged only. Merge commits and rebase merges are
  off in the repository settings, because both keep each commit's own author,
  which would let a commit naming Dependabot reach `main`.
- Keep changes focused by concern when practical: runtime logic, automation,
  docs, packaging, and website work should not be bundled casually.
- PR descriptions should explain the operational reason for the change, the
  validation performed, and any release or upgrade impact.
