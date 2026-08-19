STM_PIN ?= 0.4.0
SIBLING := $(abspath ../sketchybar-theme-manager/bin/stm)
VENDOR := $(CURDIR)/.vendor/stm

ifeq ($(wildcard $(SIBLING)),$(SIBLING))
STM_BIN ?= $(SIBLING)
else
STM_BIN ?= $(VENDOR)
endif

.PHONY: test vet run pin tidy

pin: $(STM_BIN)

$(VENDOR):
	STM_PIN_VERSION=$(STM_PIN) sh scripts/fetch-stm.sh $(VENDOR)

test: $(STM_BIN)
	STM_BIN=$(STM_BIN) STM_PIN_VERSION=$(STM_PIN) go test ./... -count=1

vet:
	go vet ./...

tidy:
	go mod tidy

run: $(STM_BIN)
	STM_BIN=$(STM_BIN) STM_PIN_VERSION=$(STM_PIN) STM_PORTAL_DEV_AUTH=1 \
		go run ./cmd/stm-portal serve
