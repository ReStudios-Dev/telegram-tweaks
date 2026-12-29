-include .env
export

.PHONY: voices demo run dev-api dev-web web proto test test-telegram

demo: web            ## всё сразу без Telegram, http://127.0.0.1:8080
	cd backend && DEMO=1 go run ./cmd/server

run: web             ## с настоящим Telegram, нужен .env
	cd backend && go run ./cmd/server

dev-api:             ## бэкенд для разработки (DEMO=1 make dev-api - без Telegram)
	cd backend && go run ./cmd/server

dev-web: web/node_modules   ## фронтенд с горячей перезагрузкой, http://localhost:5173
	cd web && npm run dev

web: web/node_modules
	cd web && npm run build

web/node_modules: web/package-lock.json
	cd web && npm ci
	@touch $@

proto:               ## нужны protoc и protoc-gen-go
	protoc -I proto --go_out=backend --go_opt=module=tgtweaks proto/tgtweaks/v1/protocol.proto
	cd web && npm run gen

voices:              ## движок озвучки и голоса, около 1 ГБ в backend/data/tts
	python3 -m venv backend/data/tts/venv
	backend/data/tts/venv/bin/pip -q install --disable-pip-version-check piper-tts==1.9.2
	backend/data/tts/venv/bin/python tools/install_tts.py backend/data/tts/voices

test:
	cd backend && go vet ./... && go test -race ./...
	cd web && npm run typecheck && npm test

test-telegram:       ## обращается к тестовым серверам Telegram
	cd backend && go test -tags telegram -v ./internal/tg
