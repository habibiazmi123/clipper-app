.PHONY: up-infra stop-infra run-api run-ingestion run-clipper run-video run-final run-face run-hook run-caption run-transcription

# Base environment variables for local execution outside of Docker
export RABBITMQ_URL ?= amqp://guest:guest@localhost:5672/
export REDIS_ADDR ?= localhost:6379
export MINIO_ENDPOINT ?= localhost:9000
export MINIO_ACCESS_KEY ?= minioadmin
export MINIO_SECRET_KEY ?= minioadmin123

# Python services typically parse REDIS_ADDR as host and REDIS_PORT as port
export REDIS_ADDR_PY ?= localhost
export REDIS_PORT_PY ?= 6379

up-infra:
	docker compose up -d rabbitmq redis minio minio-init

stop-infra:
	docker compose stop rabbitmq redis minio minio-init

down-infra:
	docker compose down

# ================================
# Go Services
# ================================
run-api:
	cd services/api && go run cmd/main.go

run-ingestion:
	cd services/ingestion && go run cmd/main.go

run-clipper:
	cd services/clipper && go run cmd/main.go

run-video:
	cd services/video-processor && go run cmd/main.go

run-final:
	cd services/final-renderer && go run cmd/main.go

# ================================
# Python Services
# ================================
# Python binary, defaults to python3.11 to ensure AI dependency wheels are pre-compiled
export PYTHON ?= python3.11

# Auto-setup virtual environments and dependencies
services/%/venv:
	cd services/$* && $(PYTHON) -m venv venv
	cd services/$* && ./venv/bin/pip install -r requirements.txt
	cd services/$* && ./venv/bin/pip install -e ../../shared/python

run-face: services/face-detection/venv
	cd services/face-detection && REDIS_ADDR=$(REDIS_ADDR_PY) REDIS_PORT=$(REDIS_PORT_PY) ./venv/bin/python main.py

run-hook: services/hook-detection/venv
	cd services/hook-detection && REDIS_ADDR=$(REDIS_ADDR_PY) REDIS_PORT=$(REDIS_PORT_PY) ./venv/bin/python main.py

run-transcription: services/transcription/venv
	cd services/transcription && REDIS_ADDR=$(REDIS_ADDR_PY) REDIS_PORT=$(REDIS_PORT_PY) ./venv/bin/python main.py

run-caption: services/caption-renderer/venv
	cd services/caption-renderer && REDIS_ADDR=$(REDIS_ADDR_PY) REDIS_PORT=$(REDIS_PORT_PY) ./venv/bin/python main.py
