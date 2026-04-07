---
name: docker
triggers:
  - docker
  - dockerfile
  - container
description: Docker container management CLI
---

## Prerequisites

All docker operations require access to the Docker daemon, typically via the Unix socket at `/var/run/docker.sock`. The `docker` CLI reads configuration from `~/.docker/config.json` if present.

## Operations

### Inspection and listing
Commands: `docker ps`, `docker images`, `docker inspect`, `docker logs`, `docker stats`, `docker top`, `docker port`, `docker diff`, `docker history`, `docker network ls`, `docker volume ls`

No additional file access needed beyond prerequisites.

### Building images
Commands: `docker build`, `docker buildx`

Reads a `Dockerfile` and build context from the working directory or a specified path. Grant read access to the directory containing the Dockerfile and any files referenced in COPY/ADD instructions.

### Running containers
Commands: `docker run`, `docker create`, `docker start`, `docker stop`, `docker restart`, `docker kill`, `docker rm`

May require network access if pulling images from a registry. Volume mounts (`-v`) require read/write access to the mounted host paths.

### Image management
Commands: `docker pull`, `docker push`, `docker tag`, `docker rmi`, `docker save`, `docker load`

`docker pull` and `docker push` require network access to container registries (e.g., `registry-1.docker.io`, `ghcr.io`, or private registries). `docker save` and `docker load` read/write tar files on the local filesystem.

### Docker Compose
Commands: `docker compose up`, `docker compose down`, `docker compose build`, `docker compose logs`, `docker compose ps`

Reads `docker-compose.yml` (or `compose.yml`) from the working directory. May reference `.env` files and other config files.
