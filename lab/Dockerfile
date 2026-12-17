ARG POSTGRES_VERSION=17
FROM postgres:${POSTGRES_VERSION}-bookworm
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends pgbackrest openssh-server ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --create-home --shell /bin/bash --groups postgres pgbackfleet \
    && passwd -d pgbackfleet >/dev/null \
    && install -d -o root -g root -m 0755 /run/sshd /etc/ssh/authorized_keys /etc/pgbackrest/conf.d
COPY lab-entrypoint.sh /usr/local/sbin/lab-entrypoint
RUN chmod 0755 /usr/local/sbin/lab-entrypoint
EXPOSE 22
ENTRYPOINT ["/usr/local/sbin/lab-entrypoint"]
CMD ["postgres"]
