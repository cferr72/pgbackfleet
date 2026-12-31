ARG POSTGRES_VERSION=17
FROM postgres:${POSTGRES_VERSION}-bookworm
# Empty installs the newest packaged pgBackRest. A Debian package version, such
# as 2.50-1.pgdg120+1, installs that one from the PostgreSQL package archive.
ARG PGBACKREST_PACKAGE=
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends openssh-server ca-certificates \
    && if [ -n "$PGBACKREST_PACKAGE" ]; then \
         echo "deb [signed-by=/usr/local/share/keyrings/postgres.gpg.asc] https://apt-archive.postgresql.org/pub/repos/apt bookworm-pgdg-archive main" > /etc/apt/sources.list.d/pgdg-archive.list \
         && apt-get update; \
       fi \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "pgbackrest${PGBACKREST_PACKAGE:+=$PGBACKREST_PACKAGE}" \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --create-home --shell /bin/bash --groups postgres pgbackfleet \
    && passwd -d pgbackfleet >/dev/null \
    && install -d -o root -g root -m 0755 /run/sshd /etc/ssh/authorized_keys /etc/pgbackrest/conf.d
COPY lab-entrypoint.sh /usr/local/sbin/lab-entrypoint
RUN chmod 0755 /usr/local/sbin/lab-entrypoint
EXPOSE 22
ENTRYPOINT ["/usr/local/sbin/lab-entrypoint"]
CMD ["postgres"]
