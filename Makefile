.PHONY: web-install web-build backend-test docker-build

IMAGE_NAME ?= local/coshub:latest

web-install:
	cd web && pnpm install

web-build:
	cd web && pnpm run build

backend-test:
	cd backend && go test -p 1 -v ./...

docker-build:
	docker build --platform linux/amd64 -f deploy/Dockerfile -t $(IMAGE_NAME) .
