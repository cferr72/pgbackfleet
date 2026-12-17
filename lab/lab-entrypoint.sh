#!/bin/sh
set -eu
: "${LAB_STANZA:?LAB_STANZA is required}"
: "${LAB_ID:?LAB_ID is required}"
mkdir -p /run/sshd /home/pgbackfleet/.ssh /repo/"$LAB_ID"
chmod 0755 /run/sshd
chmod 0700 /home/pgbackfleet/.ssh
cp /lab/authorized_keys /home/pgbackfleet/.ssh/authorized_keys
chown -R pgbackfleet:pgbackfleet /home/pgbackfleet/.ssh
chmod 0600 /home/pgbackfleet/.ssh/authorized_keys
ssh-keygen -A
cat > /etc/ssh/sshd_config <<'CONFIG'
Port 22
PermitRootLogin no
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
AllowUsers pgbackfleet
AllowAgentForwarding no
AllowTcpForwarding no
X11Forwarding no
PermitTunnel no
PermitUserEnvironment no
PermitUserRC no
CONFIG
/usr/sbin/sshd -E /tmp/sshd.log -o LogLevel=DEBUG2
if [ "${LAB_SLOW_INFO:-0}" = "1" ]; then
  cat > /usr/local/bin/pgbackrest <<'SLOW'
#!/bin/sh
case " $* " in
  *" info --output=json "*) sleep 20 ;;
esac
exec /usr/bin/pgbackrest "$@"
SLOW
  chmod 0755 /usr/local/bin/pgbackrest
fi
chgrp -R postgres /repo
chmod -R g+rwX /repo
if [ "$#" -eq 1 ] && [ "$1" = "postgres" ]; then
  set -- postgres -c wal_level=replica -c archive_mode=on -c "archive_command=pgbackrest --stanza=$LAB_STANZA archive-push %p"
fi
exec /usr/local/bin/docker-entrypoint.sh "$@"
