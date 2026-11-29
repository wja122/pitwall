ROOT := $(abspath ..)
ARTIFACTS := $(CURDIR)/artifacts
RPI_IMAGE_GEN ?= rpi-image-gen
HOST_ARCH := $(shell uname -m)

ifeq ($(HOST_ARCH),aarch64)
TARGET ?= native
else
TARGET ?= arm64
endif

ifeq ($(TARGET),native)
RUNTIME_TARGET := native
SETUP_TARGET := setup-native
SPLASH_TARGET := native
RUNTIME_BINARY := $(ROOT)/build/pitwall
SETUP_BINARY := $(ROOT)/build/pitwall-setup
else ifeq ($(TARGET),arm64)
RUNTIME_TARGET := arm64
SETUP_TARGET := setup-arm64
SPLASH_TARGET := arm64
RUNTIME_BINARY := $(ROOT)/build/pitwall-arm64
SETUP_BINARY := $(ROOT)/build/pitwall-setup
else
$(error TARGET must be native or arm64)
endif

SPLASH_BINARY := $(ROOT)/startup/pitwall-splash
ARCH_TEST_DIR := $(CURDIR)/bin
ARCH_TEST_PROBE := $(ARCH_TEST_DIR)/arch-test-arm64

ifeq ($(HOST_ARCH),aarch64)
ARCH_TEST_CC ?= gcc
else
ARCH_TEST_CC ?= aarch64-linux-gnu-gcc
endif

.PHONY: artifacts check check-rootfs arch-test image

# `native` is the supported production path: run this on a 64-bit Bookworm Pi.
# `TARGET=arm64` is available to a cross-compiling host with an aarch64 GNU
# toolchain. Neither route installs compilers into the image being generated.
artifacts:
	$(MAKE) -C $(ROOT) $(RUNTIME_TARGET) $(SETUP_TARGET)
	$(MAKE) -C $(ROOT)/startup $(SPLASH_TARGET)
	install -D -m 0755 $(RUNTIME_BINARY) $(ARTIFACTS)/opt/pitwall/pitwall
	install -D -m 0755 $(SETUP_BINARY) $(ARTIFACTS)/opt/pitwall/pitwall-setup
	install -D -m 0755 $(SPLASH_BINARY) $(ARTIFACTS)/usr/local/sbin/pitwall-splash

check:
	test -x $(ARTIFACTS)/opt/pitwall/pitwall
	test -x $(ARTIFACTS)/opt/pitwall/pitwall-setup
	test -x $(ARTIFACTS)/usr/local/sbin/pitwall-splash

# Verify the files the custom layer must place in the finished rootfs. This
# catches broken hook source paths before an image is flashed to a Pi.
check-rootfs:
	@rootfs="$(CURDIR)/work/image-pitwall-bookworm-arm64/root.ext4"; \
	test -f "$$rootfs"; \
	for path in /opt/pitwall/pitwall /opt/pitwall/pitwall-setup /usr/local/sbin/pitwall-splash /etc/systemd/system/pitwall-splash.service /etc/systemd/system/pitwall-setup.service /etc/systemd/system/pitwall.service; do \
		debugfs -R "stat $$path" "$$rootfs" 2>/dev/null | grep -q '^Inode:' || { echo "missing from image: $$path" >&2; exit 1; }; \
	done

# Arch/CachyOS does not package Debian's arch-test utility. mmdebstrap calls it
# solely to establish that the target architecture is executable through
# binfmt/QEMU; this helper performs that exact arm64 probe. It is host-only and
# is never copied into the image.
arch-test:
	install -d -m 0755 $(ARCH_TEST_DIR)
	$(ARCH_TEST_CC) -static -Os -s -o $(ARCH_TEST_PROBE) tools/arch-test-arm64.c
	install -m 0755 tools/arch-test $(ARCH_TEST_DIR)/arch-test

image: artifacts check arch-test
	PATH="$(ARCH_TEST_DIR):$$PATH" $(RPI_IMAGE_GEN) build -S $(CURDIR) -c $(CURDIR)/config/pitwall-bookworm.yaml
	$(MAKE) check-rootfs
