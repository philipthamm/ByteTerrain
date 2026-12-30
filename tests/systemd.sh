#!/usr/bin/env bash
# Run only on a disposable GitHub-hosted runner.
set -euo pipefail
test "${GITHUB_ACTIONS:-}" = true
test ! -e /etc/systemd/system/byteterrain.service
test ! -e /var/lib/byteterrain
test ! -e /usr/local/bin/byteterrain
trap 'sudo journalctl -u byteterrain -u "byteterrain-scan@*" -u byteterrain-scan.socket --no-pager; sudo cat /etc/byteterrain/config.toml; sudo ls -laR /var/lib/byteterrain' ERR
root=$(mktemp -d /var/tmp/byte-test.XXXXXX)
chmod 755 "$root"
mkdir "$root/input"
echo "Sample" > "$root/input/data.txt"
sudo ./byteterrain service install "$root/input" --host 127.0.0.1 --port 18835 --interval 5m
systemctl is-enabled byteterrain
systemctl is-active byteterrain
sudo systemd-analyze verify /etc/systemd/system/byteterrain.service
curl -fsS http://127.0.0.1:18835/ | grep ByteTerrain
sudo byteterrain service restart
for attempt in {1..20}; do
  if sudo find /var/lib/byteterrain -name '*.svg' | grep -q ByteTerrain; then break; fi
  sleep 0.5
done
sudo find /var/lib/byteterrain -name '*.svg' | grep ByteTerrain
sudo byteterrain service stop
sudo byteterrain service start
sleep 2
byteterrain service status
sudo byteterrain service uninstall
sudo test -d /var/lib/byteterrain
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -noenc \
  -keyout "$root/test.key" -out "$root/test.pem" -days 1 \
  -subj '/CN=localhost' -addext 'subjectAltName=IP:127.0.0.1'
sudo chgrp byteterrain "$root/test.key"
sudo chmod 640 "$root/test.key"
sudo ./byteterrain service install "$root/input" --host 127.0.0.1 --port 18835 \
  --https-port 18836 --tls-cert "$root/test.pem" --tls-key "$root/test.key"
curl --cacert "$root/test.pem" -fsS https://127.0.0.1:18836/manifest.webmanifest | grep standalone
curl -fsS http://127.0.0.1:18835/app-config.json | grep 18836
# Only the scanner should see the root-owned directory. A protected
# fixture exercises access without collecting data from the runner itself.
sudo mkdir -m 700 "$root/input/private"
echo "Never export this content" | sudo tee "$root/input/private/protected.txt" >/dev/null
sudo chmod 600 "$root/input/private/protected.txt"
if sudo -u byteterrain test -r "$root/input/private/protected.txt"; then exit 1; fi
sudo ./byteterrain service install "$root/input" --full-scan --host 127.0.0.1 --port 18835
systemctl is-active byteterrain-scan.socket
pid=$(systemctl show -p MainPID --value byteterrain)
sudo grep -Eq '^CapEff:[[:space:]]+0+$' "/proc/$pid/status"
sudo grep -Eq '^CapBnd:[[:space:]]+0+$' "/proc/$pid/status"
for attempt in {1..30}; do
  if sudo grep -rl --include='*.svg' 'protected.txt' /var/lib/byteterrain; then break; fi
  sleep 0.5
done
sudo grep -rl --include='*.svg' 'protected.txt' /var/lib/byteterrain
if sudo grep -rl --include='*.svg' 'Never export this content' /var/lib/byteterrain; then exit 1; fi
sudo byteterrain service restart
systemctl is-active byteterrain-scan.socket
sudo ./byteterrain service install "$root/input" --host 127.0.0.1 --port 18835
test ! -e /run/byteterrain-scan.sock
test ! -e /etc/systemd/system/byteterrain-scan@.service
echo DELETE | sudo byteterrain service uninstall --purge
sudo test ! -e /var/lib/byteterrain
