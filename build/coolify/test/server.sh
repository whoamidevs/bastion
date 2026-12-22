#!/usr/bin/env bash
# Coolify on this machine and an SSH login to it. Only for a throwaway runner.
set -euo pipefail
[ "${GITHUB_ACTIONS:-}" = true ] || { echo 'only for a throwaway CI machine'; exit 1; }
sudo apt-get update -qq
sudo apt-get install -y -qq openssh-server curl jq >/dev/null
sudo mkdir -p /run/sshd /root/.ssh
ssh-keygen -q -t ed25519 -N '' -f "$HOME/bastion_test"
sudo tee -a /root/.ssh/authorized_keys < "$HOME/bastion_test.pub" >/dev/null
sudo chmod 700 /root/.ssh && sudo chmod 600 /root/.ssh/authorized_keys
echo 'PermitRootLogin prohibit-password' | sudo tee /etc/ssh/sshd_config.d/01-test.conf >/dev/null
sudo systemctl enable --now ssh
sudo systemctl restart ssh
curl -fsSL "https://raw.githubusercontent.com/coollabsio/coolify/v${COOLIFY_VERSION}/scripts/install.sh" -o /tmp/coolify-install.sh
pass="Aa1!$(openssl rand -hex 16)"
sudo env ROOT_USERNAME=tester ROOT_USER_EMAIL=tester@example.com ROOT_USER_PASSWORD="$pass" AUTOUPDATE=false bash /tmp/coolify-install.sh "$COOLIFY_VERSION"
for _ in $(seq 60); do
  [ "$(sudo docker inspect -f '{{.State.Health.Status}}' coolify 2>/dev/null)" = healthy ] && exit 0
  sleep 3
done
echo 'coolify did not become healthy'; sudo docker ps -a; exit 1
