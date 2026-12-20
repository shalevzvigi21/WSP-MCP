#!/usr/bin/env bash
# הכנת שרת Ubuntu 24.04 חדש. מריצים כ-root פעם אחת:  bash provision.sh "ssh-ed25519 AAAA... הערה"
# מה הסקריפט עושה: משתמש ייעודי, SSH במפתח בלבד, חומת אש (22/80/443), fail2ban, עדכוני אבטחה אוטומטיים, Docker.
# מה הוא לא עושה: לא מזין מפתחות, לא מפעיל את המערכת, לא נוגע בוואטסאפ.
set -euo pipefail
[ "$(id -u)" = 0 ] || { echo "יש להריץ כ-root"; exit 1; }
KEY="${1:-}"
[[ "$KEY" == ssh-* ]] || { echo 'שימוש: bash provision.sh "<המפתח הציבורי שלך>"'; exit 1; }
USER_NAME=allwork

export DEBIAN_FRONTEND=noninteractive
apt-get update -y
apt-get install -y ufw fail2ban unattended-upgrades docker.io docker-compose-v2 git cryptsetup

id "$USER_NAME" >/dev/null 2>&1 || adduser --disabled-password --gecos "" "$USER_NAME"
usermod -aG docker "$USER_NAME"
install -d -m 700 -o "$USER_NAME" -g "$USER_NAME" "/home/$USER_NAME/.ssh"
grep -qxF "$KEY" "/home/$USER_NAME/.ssh/authorized_keys" 2>/dev/null || echo "$KEY" >> "/home/$USER_NAME/.ssh/authorized_keys"
chown "$USER_NAME:$USER_NAME" "/home/$USER_NAME/.ssh/authorized_keys"; chmod 600 "/home/$USER_NAME/.ssh/authorized_keys"

# SSH: מפתח בלבד, בלי root. נבדק לפני טעינה כדי לא לנעול את עצמך בחוץ.
cat > /etc/ssh/sshd_config.d/99-allwork.conf <<'EOC'
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin no
EOC
sshd -t
echo ">> לפני שאתה מתנתק: בחלון נוסף בדוק ש-ssh $USER_NAME@<שרת> עובד, ורק אז:  systemctl reload ssh"

ufw --force reset
ufw default deny incoming
ufw default allow outgoing
ufw allow 22/tcp
ufw allow 80/tcp
ufw allow 443/tcp
ufw --force enable

systemctl enable --now fail2ban
dpkg-reconfigure -f noninteractive unattended-upgrades
install -d -m 700 -o "$USER_NAME" -g "$USER_NAME" /srv/allwork
echo "מוכן. הצעד הבא: התחבר כ-$USER_NAME ובצע את deploy/README (ראה DEPLOY.md)."
