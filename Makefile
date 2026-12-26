.PHONY: web-install web-build backend-test docker-build ai-docker-build deploy-nas

IMAGE_NAME ?= local/coshub:latest
AI_IMAGE_NAME ?= local/coshub-ai:latest

web-install:
	cd web && pnpm install

web-build:
	cd web && pnpm run build

backend-test:
	cd backend && go test -p 1 -v ./...

docker-build:
	docker build --platform linux/amd64 -f deploy/Dockerfile -t $(IMAGE_NAME) .

ai-docker-build:
	docker build --platform linux/amd64 -f ai-worker/Dockerfile -t $(AI_IMAGE_NAME) .

deploy-nas:
	./deploy/scripts/deploy-nas.sh
