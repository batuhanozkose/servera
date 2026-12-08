# Servera's PostgreSQL image (ADR 0027): the official Debian-based image, unchanged, with the
# extensions people reach for, from PostgreSQL's own apt repository (apt.postgresql.org), which the
# official image already trusts. The entrypoint, environment variables and data layout are the
# official image's, so anything that works with postgres:<major> works here.
#
#   docker build --build-arg PG_MAJOR=18 -t servera-postgres:18 images/postgres
ARG PG_MAJOR=18
FROM postgres:${PG_MAJOR}-trixie
ARG PG_MAJOR

# One list for every major; each package exists for 16, 17 and 18 (checked when the image is built:
# a missing one fails the build rather than shipping an image without it).
RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends \
      postgresql-${PG_MAJOR}-pgvector \
      postgresql-${PG_MAJOR}-postgis-3 postgresql-${PG_MAJOR}-postgis-3-scripts \
      postgresql-${PG_MAJOR}-pgrouting postgresql-${PG_MAJOR}-h3 \
      postgresql-${PG_MAJOR}-cron postgresql-${PG_MAJOR}-partman \
      postgresql-${PG_MAJOR}-timescaledb \
      postgresql-${PG_MAJOR}-age \
      postgresql-${PG_MAJOR}-repack postgresql-${PG_MAJOR}-pgaudit postgresql-${PG_MAJOR}-hypopg \
      postgresql-${PG_MAJOR}-pg-hint-plan postgresql-${PG_MAJOR}-pg-qualstats \
      postgresql-${PG_MAJOR}-pg-stat-kcache postgresql-${PG_MAJOR}-pg-wait-sampling \
      postgresql-${PG_MAJOR}-plpgsql-check postgresql-${PG_MAJOR}-pldebugger \
      postgresql-${PG_MAJOR}-wal2json postgresql-${PG_MAJOR}-pg-failover-slots \
      postgresql-${PG_MAJOR}-http postgresql-${PG_MAJOR}-pg-ivm postgresql-${PG_MAJOR}-rum \
      postgresql-${PG_MAJOR}-orafce postgresql-${PG_MAJOR}-ip4r postgresql-${PG_MAJOR}-prefix \
      postgresql-${PG_MAJOR}-unit postgresql-${PG_MAJOR}-semver postgresql-${PG_MAJOR}-periods \
      postgresql-${PG_MAJOR}-tdigest postgresql-${PG_MAJOR}-hll postgresql-${PG_MAJOR}-set-user \
      postgresql-${PG_MAJOR}-pgtap postgresql-${PG_MAJOR}-pg-uuidv7 \
      postgresql-${PG_MAJOR}-mysql-fdw postgresql-${PG_MAJOR}-tds-fdw postgresql-${PG_MAJOR}-ogr-fdw \
      postgresql-plpython3-${PG_MAJOR} postgresql-plperl-${PG_MAJOR}; \
    rm -rf /var/lib/apt/lists/*

LABEL org.opencontainers.image.title="Servera PostgreSQL ${PG_MAJOR}" \
      org.opencontainers.image.description="The official PostgreSQL image with extensions from apt.postgresql.org" \
      org.opencontainers.image.licenses="PostgreSQL" \
      dev.servera.postgres.major="${PG_MAJOR}"
