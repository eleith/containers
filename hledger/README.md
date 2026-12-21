# 📒 hledger

An Alpine-based, amd64-only image with **hledger 2.0**.
Only the CLI is installed: no `hledger-ui` or `hledger-web`.

Use it in CI to validate journals, enforce declared accounts/commodities, and
produce reports. The upstream static binary is pinned and SHA-256 verified.
There is no fixed entrypoint, so CI runners can execute shell scripts normally.

## 🛠 Usage

Mount your journal directory, including any files referenced by `include`:

```bash
docker run --rm -v "${PWD}":/workdir -w /workdir \
  ghcr.io/eleith/containers-hledger:2.0.0 \
  hledger -f main.journal check
```

Enforce account and commodity declarations (add `account` and `commodity`
directives to your journal first):

```bash
hledger -f main.journal check accounts commodities
```

Generate a CSV report on the host:

```bash
docker run --rm -v "${PWD}":/workdir -w /workdir \
  ghcr.io/eleith/containers-hledger:2.0.0 \
  hledger -f main.journal balance -O csv > balance.csv
```

For files written inside the mount, use `--user "$(id -u):$(id -g)"` to avoid
root-owned output.

### Woodpecker

```yaml
steps:
  check-journal:
    image: ghcr.io/eleith/containers-hledger:2.0.0
    commands:
      - hledger -f main.journal check accounts commodities
      - hledger -f main.journal balance -O csv > balance.csv
```

The private registry image is `git.eleith.com/eleith.private/hledger:2.0.0`.

## 🏷 Tags

Release tags use `hledger/vX.Y.Z`. Add a zero patch for upstream `X.Y` releases:
`hledger/v2.0.0` packages upstream `2.0` and publishes `2`, `2.0`, and `2.0.0`.
See [Releases](../docs/releases.md) for `latest` and publishing.

## ⚙️ Build

```bash
docker build --platform linux/amd64 -t hledger ./hledger
docker run --rm hledger hledger --version
```

The build verifies the archive's SHA-256 and `hledger --version`. On PRs, CI
builds without publishing, then runs [`tests/smoke.sh`](tests/smoke.sh) against
the packaged CLI to check an included journal and compare its balance CSV.

| Build arg         | Default                                                            |
| ----------------- | ------------------------------------------------------------------ |
| `HLEDGER_VERSION` | `2.0`                                                              |
| `HLEDGER_SHA256`  | `59863ba8f20c9db697b152472a4f962322b62f368751a7ef9ba305ef77cffc70` |

**Base:** Alpine 3.24.2. **Architecture:** Linux amd64 only.
The image includes CA certificates and Alpine's `/bin/sh`; no Git, Make, or
Bash toolchain is bundled.
