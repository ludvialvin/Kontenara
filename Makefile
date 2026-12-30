SHELL   := /bin/bash
BIN     := kontenara
GO      := go
DEVWATCH := .devwatch/devwatch
ADDR    := :8080

.PHONY: build run run-env watch dev css css-watch test test-integration vet fmt tidy clean env docker-up docker-down docker-build

build: css
	$(GO) build -o $(BIN) ./cmd/server

# Salin contoh konfigurasi environment bila .env belum ada.
env:
	@if [ -f .env ]; then echo ".env sudah ada; tidak ditimpa"; else cp .env.example .env && echo ".env dibuat dari .env.example"; fi

run: build
	./$(BIN) -addr $(ADDR)

# Jalankan dengan variabel dari .env (biner tidak membaca .env sendiri).
run-env: build
	@set -a; [ -f .env ] && . ./.env; set +a; ./$(BIN) -addr $(ADDR)

# Biner watcher dibangun sekali dan dipakai ulang; dibangun lebih dulu (bukan
# `go run`) supaya Ctrl+C benar-benar sampai ke devwatch sehingga server anaknya
# berhenti dengan rapi dan port tidak tertinggal.
$(DEVWATCH): $(wildcard tools/devwatch/*.go)
	@mkdir -p $(dir $(DEVWATCH))
	@$(GO) build -o $(DEVWATCH) ./tools/devwatch

# Hanya watcher Go/template. CSS di-build sekali di awal, lalu Tailwind tidak
# ikut berjalan — pakai `make dev` bila class Tailwind juga berubah.
watch: css $(DEVWATCH)
	@./$(DEVWATCH) -addr $(ADDR)

# Mode pengembangan lengkap: Tailwind watch untuk CSS + watcher Go/template.
dev: css $(DEVWATCH)
	@( cd web && npm run watch:css ) & \
	 CSS_PID=$$!; \
	 trap 'kill $$CSS_PID 2>/dev/null' EXIT INT TERM; \
	 echo "make dev: Tailwind watch berjalan (pid $$CSS_PID)"; \
	 ./$(DEVWATCH) -addr $(ADDR)

css:
	cd web && npm install --no-audit --no-fund && npm run build:css

css-watch:
	cd web && npm run watch:css

test:
	$(GO) test ./... -count=1

# Tes integrasi MySQL memakai database terpisah (kontenara_test) yang dibuat
# otomatis. Set CG_TEST_MYSQL untuk mengarah ke server lain.
CG_TEST_MYSQL ?= root:mysql@tcp(mysql81:3306)/kontenara_test?parseTime=true
test-integration:
	CG_TEST_MYSQL="$(CG_TEST_MYSQL)" $(GO) test ./internal/database -count=1 -v

vet:
	$(GO) vet ./...

fmt:
	gofmt -w .

tidy:
	$(GO) mod tidy

clean:
	rm -f $(BIN)
	rm -rf $(dir $(DEVWATCH))

# ---- Docker ----
docker-build:
	docker compose build

docker-up:
	docker compose up -d --build

docker-down:
	docker compose down
