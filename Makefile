PI      ?= pitwall.local          # override with PI=192.168.x.x
PI_USER ?= pi
PI_DIR  ?= /home/pi

BINARY   := pitwall
CLIB_DIR := vendor/rpi-rgb-led-matrix
CLIB     := $(CLIB_DIR)/lib/librgbmatrix.a

.PHONY: all native stub deploy clean

all: $(BINARY)

# Cross-compile for Pi (requires gcc-aarch64-linux-gnu):
#   sudo apt install gcc-aarch64-linux-gnu
$(BINARY): $(CLIB)
	CGO_ENABLED=1 \
	GOARCH=arm64 \
	GOOS=linux \
	CC=aarch64-linux-gnu-gcc \
	go build -o $(BINARY) ./cmd/pitwall

# Build natively on the Pi (run this if building directly on hardware):
native: $(CLIB)
	CGO_ENABLED=1 go build -o $(BINARY) ./cmd/pitwall

# Build the C library from the vendored submodule.
$(CLIB):
	$(MAKE) -C $(CLIB_DIR)/lib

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
