BINARY    := pitwall-splash
CLIB_DIR  := ../third_party/rpi-rgb-led-matrix
CLIB      := $(CLIB_DIR)/lib/librgbmatrix.a

# ── Targets ──────────────────────────────────────────────────────────────────

.PHONY: all native stub clean clean-clib deploy

all: $(BINARY)

# Cross-compile for Pi (requires gcc-aarch64-linux-gnu):
#   sudo apt install gcc-aarch64-linux-gnu
# Statically linked for the same reason as the main pitwall binary (see
# ../Makefile): the dev machine's glibc is almost always newer than the
# Pi's, so a dynamically-linked cross build fails on-device with a
# GLIBC_2.NN not found error. -tags netgo avoids the matching DNS-via-NSS
# trap, though this binary doesn't do networking beyond localhost today.
$(BINARY): LIB_CC  := aarch64-linux-gnu-gcc
$(BINARY): LIB_CXX := aarch64-linux-gnu-g++
$(BINARY): $(CLIB)
	CGO_ENABLED=1 \
	GOARCH=arm64 \
	GOOS=linux \
	CC=aarch64-linux-gnu-gcc \
	go build -tags netgo -ldflags '-linkmode external -extldflags "-static"' -o $(BINARY) .

# Build natively on the Pi (run this if building directly on hardware):
native: LIB_CC  := cc
native: LIB_CXX := g++
native: $(CLIB)
	CGO_ENABLED=1 go build -o $(BINARY) .

# Build the C library from the vendored submodule (shared with the main
# pitwall binary — see ../third_party/rpi-rgb-led-matrix, no separate
# submodule needed here).
$(CLIB):
	$(MAKE) -C $(CLIB_DIR)/lib CC=$(LIB_CC) CXX=$(LIB_CXX)

clean-clib:
	$(MAKE) -C $(CLIB_DIR)/lib clean

# Local preview build (no hardware, no cross-compiler needed):
#   make stub   →  http://localhost:7475/ for live animation preview
stub:
	CGO_ENABLED=0 go build -o pitwall-splash-stub .
	./pitwall-splash-stub

clean:
	rm -f $(BINARY) pitwall-splash-stub

# Deploy to Pi (adjust host as needed):
deploy: $(BINARY)
	scp $(BINARY) pitwall@pitwall:/usr/local/bin/pitwall-splash
