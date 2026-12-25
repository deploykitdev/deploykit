#!/bin/sh
# deploykit agent installer {{.Version}}.
set -eu

DIST_URL='{{.DistURL}}'
RELEASE_URL='{{.ReleaseURL}}'
BIN={{.Bin}}
ETC=/etc/deploykit-agent
STATE=/var/lib/deploykit-agent
UNIT=/etc/systemd/system/deploykit-agent.service
DROPIN={{.SSHDropInPath}}

JOIN='' VERSION='' SUMS='' DOCKER=1 AUTO_UPDATES=1 UNINSTALL=0
while [ $# -gt 0 ]; do
  case "$1" in
    --join) JOIN=$2; shift 2 ;;
    --version) VERSION=$2; shift 2 ;;
    --sha256) SUMS=$2; shift 2 ;;
    --dist) DIST_URL=$2; shift 2 ;;
    --skip-docker) DOCKER=0; shift ;;
    --skip-auto-updates) AUTO_UPDATES=0; shift ;;
    --uninstall) UNINSTALL=1; shift ;;
    *) echo "deploykit: unknown option $1" >&2; exit 2 ;;
  esac
done
say() { echo "deploykit: $*"; }
[ "$(id -u)" = 0 ] || { say "run as root (| sudo sh -s -- ...)" >&2; exit 1; }

reload_sshd() {
  systemctl try-reload-or-restart ssh.service 2>/dev/null || systemctl try-reload-or-restart sshd.service 2>/dev/null || true
}

if [ "$UNINSTALL" = 1 ]; then
  systemctl disable --now deploykit-agent.service deploykit-agent-rollback.timer 2>/dev/null || true
  systemctl stop 'dk-job-*.service' 'dk-agent-rollback-*.timer' 2>/dev/null || true
  rm -f "$UNIT" /etc/systemd/system/deploykit-agent-rollback.service /etc/systemd/system/deploykit-agent-rollback.timer
  rm -f "$BIN" "$BIN.prev" "$BIN.next" "$DROPIN"
  rm -rf "$ETC" "$STATE"
  userdel deploykit 2>/dev/null || true
  if [ -f /root/.ssh/authorized_keys ]; then
    sed -i '/ {{.RootKeyComment}}[0-9a-f]*$/d' /root/.ssh/authorized_keys
  fi
  systemctl daemon-reload
  if sshd -t; then reload_sshd; fi
  say "agent removed; apps keep running, and Docker is left as it is"
  exit 0
fi

[ -n "$JOIN" ] && [ -n "$VERSION" ] && [ -n "$SUMS" ] || { say "--join, --version and --sha256 are required" >&2; exit 2; }
case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) say "unsupported machine $(uname -m)" >&2; exit 1 ;;
esac
SUM=$(printf '%s\n' "$SUMS" | tr ',' '\n' | sed -n "s/^$ARCH=//p")
[ -n "$SUM" ] || { say "no agent build for $ARCH" >&2; exit 1; }

matches() { echo "$SUM  $1" | sha256sum -c --status >/dev/null 2>&1; }
if ! matches "$BIN"; then
  TMP=$(mktemp)
  FROM=''
  if [ -n "$DIST_URL" ] && curl -fsS --connect-timeout 3 --max-time 120 -o "$TMP" "$DIST_URL/$VERSION/$ARCH" &&
     matches "$TMP"; then
    FROM=$DIST_URL
  elif curl -fsS --connect-timeout 5 --max-time 300 --retry 5 --retry-all-errors -o "$TMP" "$RELEASE_URL/v$VERSION/deploykit-agent-linux-$ARCH" &&
     matches "$TMP"; then
    FROM=$RELEASE_URL
  fi
  [ -n "$FROM" ] || { rm -f "$TMP"; say "no download of agent $VERSION matches sha256 $SUM" >&2; exit 1; }
  install -m 0755 "$TMP" "$BIN"
  rm -f "$TMP"
  say "agent $VERSION downloaded from $FROM"
fi

mkdir -p "$ETC" "$STATE"
chmod 0755 "$ETC"
"$BIN" setup "$JOIN"

id deploykit >/dev/null 2>&1 || useradd --system --no-create-home --home-dir /nonexistent --shell /bin/sh deploykit
cat > "$DROPIN" <<'EOF'
{{.SSHDropIn}}EOF
mkdir -p -m 0755 /run/sshd
ssh_problem() {
  if ! OUT=$(sshd -t 2>&1); then echo "sshd_invalid $(echo "$OUT" | head -1)"; return; fi
  EFF=$(sshd -T -C user=deploykit,host=deploykit,addr=192.0.2.1,laddr=192.0.2.2,lport=22 2>/dev/null) || { echo "sshd_unreadable sshd -T failed"; return; }
  echo "$EFF" | grep -qx "forcecommand $BIN connect --stdio" || { echo "dropin_ignored an earlier Match or Include wins"; return; }
  echo "$EFF" | grep -qx "pubkeyauthentication yes" || { echo "pubkey_off PubkeyAuthentication is off for deploykit"; return; }
  ALLOW=$(echo "$EFF" | sed -n 's/^allowusers //p')
  if [ -n "$ALLOW" ] && ! echo "$ALLOW" | grep -Eqx 'deploykit(@.*)?|\*'; then
    echo "allow_users AllowUsers $(echo $ALLOW)"; return
  fi
  if echo "$EFF" | sed -n 's/^denyusers //p' | grep -Eqx 'deploykit(@.*)?|\*'; then
    echo "deny_users DenyUsers includes deploykit"; return
  fi
  GROUPS_ALLOWED=$(echo "$EFF" | sed -n 's/^allowgroups //p')
  if [ -n "$GROUPS_ALLOWED" ] && ! echo "$GROUPS_ALLOWED" | grep -Eqx "deploykit|\*"; then
    echo "allow_groups AllowGroups $(echo $GROUPS_ALLOWED)"; return
  fi
}
PROBLEM=$(ssh_problem)
if [ -n "$PROBLEM" ]; then
  sshd -t 2>/dev/null || rm -f "$DROPIN"
  echo "unavailable $PROBLEM" > "$STATE/ssh-carrier"
  say "ssh carrier unavailable: $PROBLEM"
else
  PORTS=$(sshd -T 2>/dev/null | sed -n 's/^port //p' | tr '\n' ',' | sed 's/,$//')
  echo "ok $PORTS" > "$STATE/ssh-carrier"
  say "ssh carrier ready (sshd on port $PORTS)"
fi
if sshd -t 2>/dev/null; then reload_sshd; fi

cat > "$UNIT" <<EOF
[Unit]
Description=deploykit agent
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
Environment=GODEBUG=disablethp=1
ExecStart=$BIN run
Restart=always
RestartSec=1
TimeoutStopSec=10
RuntimeDirectory=deploykit-agent
RuntimeDirectoryMode=0750

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable deploykit-agent.service >/dev/null 2>&1
systemctl restart deploykit-agent.service
say "agent $VERSION installed"

if [ "$DOCKER" = 1 ] && ! command -v docker >/dev/null 2>&1; then
  GETDOCKER=$(mktemp)
  if curl -fsSL --retry 3 -o "$GETDOCKER" https://get.docker.com && sh "$GETDOCKER" </dev/null; then
    say "Docker $(docker version --format '{{"{{"}}.Server.Version{{"}}"}}' 2>/dev/null) installed"
  else
    say "Docker install failed; the agent is installed" >&2
  fi
  rm -f "$GETDOCKER"
fi

apt_get() { DEBIAN_FRONTEND=noninteractive apt-get -y -o DPkg::Lock::Timeout=600 "$@" </dev/null; }
if [ "$AUTO_UPDATES" = 1 ] && command -v apt-get >/dev/null 2>&1 && ! command -v unattended-upgrade >/dev/null 2>&1; then
  apt_get update || true
  if apt_get install unattended-upgrades; then
    say "security updates install by themselves from now on"
  else
    say "automatic security updates couldn't be set up; the agent is installed" >&2
  fi
fi
