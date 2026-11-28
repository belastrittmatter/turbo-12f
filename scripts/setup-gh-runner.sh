#!/usr/bin/env bash
# Installs or refreshes a free self-hosted GitHub Actions runner on macOS or Linux.
set -euo pipefail

REPO="All-Chat-Bridge-for-CRM/ConvoRelay"
TOKEN="${GH_RUNNER_TOKEN:-}"
RUNNER_DIR="$HOME/actions-runner"
RUNNER_NAME="$(hostname -s)"
LABELS="self-hosted,t12-host"

while [ $# -gt 0 ]; do
  case "$1" in
    --repo)
      [ $# -ge 2 ] || { echo "setup-gh-runner: --repo requires a value" >&2; exit 2; }
      REPO="$2"; shift 2 ;;
    --token)
      [ $# -ge 2 ] || { echo "setup-gh-runner: --token requires a value" >&2; exit 2; }
      TOKEN="$2"; shift 2 ;;
    --dir)
      [ $# -ge 2 ] || { echo "setup-gh-runner: --dir requires a value" >&2; exit 2; }
      RUNNER_DIR="$2"; shift 2 ;;
    --name)
      [ $# -ge 2 ] || { echo "setup-gh-runner: --name requires a value" >&2; exit 2; }
      RUNNER_NAME="$2"; shift 2 ;;
    --labels)
      [ $# -ge 2 ] || { echo "setup-gh-runner: --labels requires a value" >&2; exit 2; }
      LABELS="$2"; shift 2 ;;
    -h|--help)
      cat <<'EOF'
Usage: GH_RUNNER_TOKEN=... setup-gh-runner.sh [--repo owner/name] [--token TOKEN|-] [--dir ~/actions-runner] [--name NAME] [--labels self-hosted,t12-host]
Note: workflows run as the installing OS user; use only on private/trusted repos or under a dedicated OS user.
EOF
      exit 0
      ;;
    *)
      echo "setup-gh-runner: unknown argument: $1" >&2
      exit 2
      ;;
  esac
done

if [ "$TOKEN" = "-" ]; then
  IFS= read -r TOKEN || true
fi

if [ -z "$TOKEN" ]; then
  cat >&2 <<EOF
setup-gh-runner: GH_RUNNER_TOKEN (or --token) is required.
Generate a registration token at:
  https://github.com/${REPO}/settings/actions/runners/new
or with an admin token:
  gh api -X POST repos/${REPO}/actions/runners/registration-token --jq .token
EOF
  exit 2
fi

case "$(uname -s)" in
  Darwin) os="osx" ;;
  Linux)
    os="linux"
    if [ "$(id -u)" -eq 0 ]; then
      echo "setup-gh-runner: run as your non-root user on Linux (the script uses sudo only for svc.sh)" >&2
      exit 1
    fi
    ;;
  *) echo "setup-gh-runner: unsupported OS $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch="x64" ;;
  arm64|aarch64) arch="arm64" ;;
  *) echo "setup-gh-runner: unsupported arch $(uname -m)" >&2; exit 1 ;;
esac

mkdir -p "$RUNNER_DIR"
RUNNER_DIR="$(cd "$RUNNER_DIR" && pwd -P)"
cd "$RUNNER_DIR"

if [ ! -x "./config.sh" ]; then
  command -v python3 >/dev/null 2>&1 || { echo "setup-gh-runner: python3 is required to parse release metadata and checksums" >&2; exit 1; }
  release_json="$(curl -fsSL https://api.github.com/repos/actions/runner/releases/latest)"
  asset_info="$(python3 -c '
import json, sys
os_name, arch = sys.argv[1], sys.argv[2]
data = json.load(sys.stdin)
tag = (data.get("tag_name") or "").lstrip("v")
prefix = f"actions-runner-{os_name}-{arch}-{tag}.tar.gz"
for asset in data.get("assets", []):
    if asset.get("name") == prefix:
        digest = asset.get("digest") or ""
        if not digest.startswith("sha256:"):
            sys.exit(2)
        print(asset["name"])
        print(asset["browser_download_url"])
        print(digest.removeprefix("sha256:"))
        sys.exit(0)
sys.exit(1)
' "$os" "$arch" <<<"$release_json")" || { echo "setup-gh-runner: failed to resolve verified runner release asset" >&2; exit 1; }
  tarball="$(printf '%s\n' "$asset_info" | sed -n '1p')"
  dl_url="$(printf '%s\n' "$asset_info" | sed -n '2p')"
  expected_sha="$(printf '%s\n' "$asset_info" | sed -n '3p')"
  [ -n "$tarball" ] && [ -n "$dl_url" ] && [ -n "$expected_sha" ] || { echo "setup-gh-runner: incomplete asset metadata" >&2; exit 1; }
  trap 'rm -f "$RUNNER_DIR/$tarball"' EXIT
  curl -fsSL -o "$tarball" "$dl_url"
  if command -v sha256sum >/dev/null 2>&1; then
    printf '%s  %s\n' "$expected_sha" "$tarball" | sha256sum -c -
  else
    printf '%s  %s\n' "$expected_sha" "$tarball" | shasum -a 256 -c -
  fi
  tar xzf "$tarball"
  rm -f "$tarball"
  trap - EXIT
fi

svc_run() {
  if [ "$os" = "linux" ]; then
    sudo ./svc.sh "$@"
  else
    ./svc.sh "$@"
  fi
}

if [ -x "./svc.sh" ]; then
  svc_run stop >/dev/null 2>&1 || true
  svc_run uninstall >/dev/null 2>&1 || true
fi

./config.sh --unattended --replace \
  --url "https://github.com/${REPO}" \
  --token "$TOKEN" \
  --name "$RUNNER_NAME" \
  --labels "$LABELS"

if [ "$os" = "linux" ]; then
  svc_run install "$(id -un)"
else
  svc_run install
fi
svc_run start
echo "self-hosted GitHub runner '$RUNNER_NAME' started for $REPO (labels: $LABELS; runs jobs as OS user $(id -un))"
