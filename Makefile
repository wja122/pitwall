GO ?= go
GO_LDFLAGS ?= -s -w
CROSS_PREFIX ?= aarch64-linux-gnu-
PI ?= pitwall
PI_USER ?= pitwall
PI_DIR ?= /home/pitwall/pitwall
MATRIX_SOURCE := $(CURDIR)/startup/vendor/rpi-rgb-led-matrix
NATIVE_LIB := $(CURDIR)/build/matrix-native
ARM64_LIB := $(CURDIR)/build/matrix-arm64
RELEASE_DIR := $(CURDIR)/build/pitwall-arm64-bundle
RELEASE_TARBALL := $(CURDIR)/build/pitwall-arm64.tar.gz

.PHONY: all stub run diagnostic native arm64 setup setup-native setup-arm64 bundle-arm64 deploy-go deploy-arm64 clib-native clib-arm64 test
all: stub
stub:
	mkdir -p build
	CGO_ENABLED=0 $(GO) build -o build/pitwall-stub ./cmd/pitwall
run: stub
	./build/pitwall-stub -config build/go-config.json -config-fallback config.example.json
diagnostic: stub
	./build/pitwall-stub -diagnostic

# Separate trees prevent mixing host and ARM object files. Refresh source copies
# on each build; upstream make handles incremental compilation within each tree.
clib-native:
	mkdir -p $(NATIVE_LIB)
	tar -C $(MATRIX_SOURCE) --exclude='.git' --exclude='*.o' --exclude='*.a' --exclude='*.so*' --exclude='compiler-flags' -cf - . | tar -C $(NATIVE_LIB) -xf -
	$(MAKE) -C $(NATIVE_LIB)/lib CC=gcc CXX=g++ AR=ar librgbmatrix.a
clib-arm64:
	mkdir -p $(ARM64_LIB)
	tar -C $(MATRIX_SOURCE) --exclude='.git' --exclude='*.o' --exclude='*.a' --exclude='*.so*' --exclude='compiler-flags' -cf - . | tar -C $(ARM64_LIB) -xf -
	$(MAKE) -C $(ARM64_LIB)/lib CC=$(CROSS_PREFIX)gcc CXX=$(CROSS_PREFIX)g++ AR=$(CROSS_PREFIX)ar CPU_ARCH_FLAGS= librgbmatrix.a
native: clib-native
	CGO_ENABLED=1 CC=gcc CGO_LDFLAGS="-L$(NATIVE_LIB)/lib" $(GO) build -ldflags="$(GO_LDFLAGS)" -tags hardware -o build/pitwall ./cmd/pitwall
arm64: clib-arm64
	CGO_ENABLED=1 GOOS=linux GOARCH=arm64 CC=$(CROSS_PREFIX)gcc CGO_LDFLAGS="-L$(ARM64_LIB)/lib" $(GO) build -ldflags="$(GO_LDFLAGS)" -tags hardware -o build/pitwall-arm64 ./cmd/pitwall
setup:
	mkdir -p build
	CGO_ENABLED=0 $(GO) build -o build/pitwall-setup ./cmd/pitwall-setup
setup-native: clib-native
	CGO_ENABLED=1 CC=gcc CGO_LDFLAGS="-L$(NATIVE_LIB)/lib" $(GO) build -ldflags="$(GO_LDFLAGS)" -tags hardware -o build/pitwall-setup ./cmd/pitwall-setup
setup-arm64: clib-arm64
	CGO_ENABLED=1 GOOS=linux GOARCH=arm64 CC=$(CROSS_PREFIX)gcc CGO_LDFLAGS="-L$(ARM64_LIB)/lib" $(GO) build -ldflags="$(GO_LDFLAGS)" -tags hardware -o build/pitwall-setup ./cmd/pitwall-setup
bundle-arm64: arm64 setup-arm64
	$(MAKE) -C startup arm64 CROSS_PREFIX=$(CROSS_PREFIX)
	install -D -m 0755 build/pitwall-arm64 $(RELEASE_DIR)/opt/pitwall/pitwall
	install -D -m 0755 build/pitwall-setup $(RELEASE_DIR)/opt/pitwall/pitwall-setup
	install -D -m 0755 startup/pitwall-splash $(RELEASE_DIR)/usr/local/sbin/pitwall-splash
	install -D -m 0644 config.example.json $(RELEASE_DIR)/etc/pitwall/config.example.json
	install -D -m 0644 systemd/pitwall.service $(RELEASE_DIR)/systemd/pitwall.service
	install -D -m 0644 systemd/pitwall-setup.service $(RELEASE_DIR)/systemd/pitwall-setup.service
	install -D -m 0644 systemd/pitwall-splash.service $(RELEASE_DIR)/systemd/pitwall-splash.service
	install -D -m 0755 install/install-pitwall.sh $(RELEASE_DIR)/install-pitwall.sh
	tar -C $(RELEASE_DIR) -czf $(RELEASE_TARBALL) .
	@echo "Built $(RELEASE_TARBALL)"
deploy-go: arm64
	scp build/pitwall-arm64 "$(PI_USER)@$(PI):$(PI_DIR)/pitwall-go"
deploy-arm64:
	./install/deploy-pitwall.sh "$(PI_USER)@$(PI)"
test:
	$(GO) test -race ./...
