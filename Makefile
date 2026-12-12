.PHONY: build test test-race lint run migrate bots frontend clean

build: frontend
	go build -o bin/octopusd ./cmd/octopusd
	go build -o bin/octopus-migrate ./cmd/octopus-migrate

test:
	go test ./...

test-race:
	go test -race ./...

lint:
	go vet ./...
	staticcheck ./...
	govulncheck ./...

run: bots build
	mkdir -p data
	./bin/octopus-migrate -config etc/config-local.yaml
	./bin/octopusd -config etc/config-local.yaml

migrate: build
	mkdir -p data
	./bin/octopus-migrate -config etc/config-local.yaml

bots:
	bash script/build_bots.sh

frontend:
	cd frontend && pnpm install --frozen-lockfile && pnpm build
	# vite emptyOutDir 会物理删除 .gitkeep，重建以免误提交后 go:embed 失效
	touch web/dist/.gitkeep

clean:
	rm -rf bin data