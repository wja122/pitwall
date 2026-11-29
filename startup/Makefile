BINARY := pitwall-splash
CROSS_PREFIX ?= aarch64-linux-gnu-
ROOT := $(abspath ..)
GO_LDFLAGS ?= -s -w

.PHONY: all native arm64 stub deploy
all: arm64
arm64:
	$(MAKE) -C $(ROOT) clib-arm64 CROSS_PREFIX=$(CROSS_PREFIX)
	CGO_ENABLED=1 GOARCH=arm64 GOOS=linux CC=$(CROSS_PREFIX)gcc CGO_LDFLAGS="-L$(ROOT)/build/matrix-arm64/lib" go build -ldflags="$(GO_LDFLAGS)" -o $(BINARY) .
native:
	$(MAKE) -C $(ROOT) clib-native
	CGO_ENABLED=1 CC=gcc CGO_LDFLAGS="-L$(ROOT)/build/matrix-native/lib" go build -ldflags="$(GO_LDFLAGS)" -o $(BINARY) .
stub:
	mkdir -p $(ROOT)/build
	CGO_ENABLED=0 go build -o $(ROOT)/build/pitwall-splash-stub .
	$(ROOT)/build/pitwall-splash-stub
deploy: arm64
	scp $(BINARY) pitwall@pitwall:/usr/local/bin/pitwall-splash
