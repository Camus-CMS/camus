#!/usr/bin/env bash
# Installs Camus on the machine Packer builds the image of (camus.pkr.hcl), from the folder build.sh filled, which
# Packer copies to /tmp/camus: the programs, what camus-setup seeds and offers, the unit, and a note for whoever signs
# in first. Then it removes what the build leaves behind, so that every instance of the image starts as new. Run as
# root.
set -euo pipefail
src=/tmp/camus

# What camus-setup takes (getent, runuser, curl) is part of Amazon Linux 2023.
dnf -y -q upgrade

id camus >/dev/null 2>&1 || useradd --system --home-dir /srv/camus --shell /usr/sbin/nologin camus

install -m 0755 "$src"/bin/* /usr/local/bin/
install -m 0755 "$src/camus-setup" /usr/local/sbin/camus-setup
install -d -m 0755 /usr/local/share/camus /usr/local/share/doc/camus
cp -R "$src/seed" "$src/catalog" /usr/local/share/camus/
chmod -R a+rX /usr/local/share/camus
install -m 0644 "$src/LICENSE" "$src/NOTICE" "$src/THIRD_PARTY_NOTICES.md" /usr/local/share/doc/camus/
install -m 0644 "$src/camus.service" /etc/systemd/system/camus.service
install -d -m 0755 /etc/camus

# Everything Camus writes lies under /srv/camus (see ReadWritePaths in camus.service).
install -d -o camus -g camus -m 0750 /srv/camus /srv/camus/content /srv/camus/data
for mount in sites site-store library themes extensions languages drafts; do
	install -d -o camus -g camus -m 0750 "/srv/camus/content/$mount"
done

# Until camus-setup ran, whoever signs in reads what to do (camus-setup writes the addresses here afterwards).
install -d -m 0755 /etc/motd.d
cat >/etc/motd.d/30-camus <<'EOF'

  Camus is not set up yet. Set it up with:  sudo camus-setup

EOF

systemctl daemon-reload

# What the build leaves behind: the key Packer signed in with, the host keys of SSH (sshd-keygen makes new ones at the
# first start), the state of cloud-init, the logs, the files of the build.
rm -rf "$src"
rm -f /home/ec2-user/.ssh/authorized_keys /root/.ssh/authorized_keys
rm -f /etc/ssh/ssh_host_*
cloud-init clean --logs
journalctl --rotate --vacuum-time=1s >/dev/null 2>&1 || true
rm -f /home/ec2-user/.bash_history /root/.bash_history
