.PHONY: web notices deps run image test

# Front-end packages, at the versions in web/package-lock.json.
web/node_modules: web/package.json web/package-lock.json
	cd web && npm ci --no-audit --no-fund
	touch web/node_modules

web: web/node_modules
	cd web && npm run build

# The third-party license notices, as shipped in the image and with releases.
notices: web
	sh scripts/notices.sh > THIRD_PARTY_NOTICES.txt

# One-time, with network access: fetches the dependencies and writes go.sum. Commit go.mod and go.sum.
deps:
	go get modernc.org/sqlite@latest golang.org/x/crypto@latest
	go mod tidy

run: web
	mkdir -p sample sample-db
	DATA_DIR=./sample DB_DIR=./sample-db LISTEN=:8080 go run ./server

image:
	podman build -t localhost/mediabind:latest -f Containerfile .

test: web/node_modules
	go vet ./...
	go test ./...
	cd web && npm run typecheck && npm test
