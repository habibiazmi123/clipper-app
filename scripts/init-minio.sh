#!/bin/sh
# Wait for MinIO to start
until curl -s http://localhost:9000/minio/health/live; do
  echo "Waiting for MinIO to start..."
  sleep 2
done

# We handle the initialization via docker-compose (minio-init service)
# This script is a placeholder in case we want to run initialization locally outside docker
echo "MinIO initialization should be handled by docker-compose minio-init."
