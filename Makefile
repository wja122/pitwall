PI      ?= 10.0.1.127       # override with PI=192.168.x.x
PI_USER ?= pitwall
PI_DIR  ?= /home/pitwall

BINARY   := pitwall
CLIB_DIR := third_party/rpi-rgb-led-matrix
CLIB     := $(CLIB_DIR)/lib/librgbmatrix.a

.PHONY: all native stub deploy clean clean-clib

all: $(BINARY)

# Cross-compile for Pi (requires gcc-aarch64-linux-gnu):
#   sudo apt install gcc-aarch64-linux-gnu
# Target-specific vars below make sure $(CLIB) is (re)built with the matching
# compiler for whichever of these two targets pulled it in — the C library
# needs to be arm64 for a cross build and host-arch for a native one.
$(BINARY): LIB_CC  := aarch64-linux-gnu-gcc
$(BINARY): LIB_CXX := aarch64-linux-gnu-g++
# Statically linked: the cross-compiler's glibc (whatever the dev machine
# ships) is almost always newer than the Pi's, so a dynamically-linked binary
# built here fails on the Pi with "GLIBC_2.NN not found". Static linking
# bakes in the glibc it was built against instead of depending on the Pi's.
# -tags netgo forces Go's pure-Go DNS resolver instead of cgo's getaddrinfo —
# needed because glibc NSS modules are dlopen'd even from "static" binaries
# and would silently break hostname lookups once modules start making
# network calls (weather, F1 APIs).
$(BINARY): $(CLIB)
	CGO_ENABLED=1 \
	GOARCH=arm64 \
	GOOS=linux \
	CC=aarch64-linux-gnu-gcc \
	go build -tags netgo -ldflags '-linkmode external -extldflags "-static"' -o $(BINARY) ./cmd/pitwall

# Build natively on the Pi (run this if building directly on hardware):
native: LIB_CC  := cc
native: LIB_CXX := g++
native: $(CLIB)
	CGO_ENABLED=1 go build -o $(BINARY) ./cmd/pitwall

# Build the C library from the vendored submodule. NOTE: $(CLIB) is a single
# file path shared by both the cross and native targets — if you switch from
# one to the other on the same checkout, run `make clean-clib` first, or
# make(1) will happily link the wrong-architecture .a it finds on disk.
$(CLIB):
	$(MAKE) -C $(CLIB_DIR)/lib CC=$(LIB_CC) CXX=$(LIB_CXX)

clean-clib:
	$(MAKE) -C $(CLIB_DIR)/lib clean

# Local preview build (no hardware, no cross-compiler needed):
#   make stub   →  http://localhost:7500/ for live preview
stub:
	CGO_ENABLED=0 go build -o pitwall-stub ./cmd/pitwall
	./pitwall-stub

# Cross-compile and push to Pi (adjust PI/PI_USER/PI_DIR as needed):
deploy: $(BINARY)
	scp $(BINARY) $(PI_USER)@$(PI):$(PI_DIR)/pitwall
	ssh $(PI_USER)@$(PI) "sudo systemctl restart pitwall || sudo $(PI_DIR)/pitwall"

clean:
	rm -f $(BINARY) pitwall-stub
