BINARY    := pitwall-splash
CLIB_DIR  := vendor/rpi-rgb-led-matrix
CLIB      := $(CLIB_DIR)/lib/librgbmatrix.a

# ── Targets ──────────────────────────────────────────────────────────────────

.PHONY: all clean clib

all: $(BINARY)

# Cross-compile for Pi (requires gcc-aarch64-linux-gnu):
#   sudo apt install gcc-aarch64-linux-gnu
$(BINARY): $(CLIB)
	CGO_ENABLED=1 \
	GOARCH=arm64 \
	GOOS=linux \
	CC=aarch64-linux-gnu-gcc \
	go build -o $(BINARY) .

# Build natively on the Pi (run this if building directly on hardware):
native: $(CLIB)
	CGO_ENABLED=1 go build -o $(BINARY) .

# Build the C library from the vendored submodule.
# Run: git submodule update --init startup/vendor/rpi-rgb-led-matrix
$(CLIB):
	$(MAKE) -C $(CLIB_DIR)/lib

# Local preview build (no hardware, no cross-compiler needed):
#   make stub   →  http://localhost:7475/ for live animation preview
stub:
	CGO_ENABLED=0 go build -o pitwall-splash-stub .
	./pitwall-splash-stub

clean:
	rm -f $(BINARY) pitwall-splash-stub

# ── One-time setup ───────────────────────────────────────────────────────────
# From the repo root:
#   git submodule add https://github.com/hzeller/rpi-rgb-led-matrix startup/vendor/rpi-rgb-led-matrix
#
# After cloning a fresh copy:
#   git submodule update --init startup/vendor/rpi-rgb-led-matrix
#
# Deploy to Pi (adjust host as needed):
deploy: $(BINARY)
	scp $(BINARY) pitwall@pitwall:/usr/local/bin/pitwall-splash
