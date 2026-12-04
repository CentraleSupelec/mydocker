#!/bin/bash
set -e

USER=${1:-mydocker}
KEY=${2:-~/.ssh/id_rsa.pub}

sudo useradd -m -s /bin/bash -u 10000 "$USER" || true
sudo mkdir -p /home/$USER/.ssh
sudo cp "$KEY" /home/$USER/.ssh/authorized_keys
sudo chown -R $USER:$USER /home/$USER/.ssh
sudo chmod 700 /home/$USER/.ssh
sudo chmod 600 /home/$USER/.ssh/authorized_keys

# allow docker group sudo without password
sudo bash -c "echo '%docker ALL=(ALL) NOPASSWD: /usr/bin/docker' >> /etc/sudoers.d/docker"
echo "SSH setup complete for user $USER"