FROM ghcr.io/garethgeorge/backrest:v1.15.1@sha256:6336dc6ec7d0daf4a2256235b1191e548d2d4d93bbd038e92fbb912822a37e5d

RUN apk add --no-cache python3 postgresql18-client

COPY backup-databases.py /usr/local/lib/homelab/backup-databases.py
