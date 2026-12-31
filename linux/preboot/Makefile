# SPDX-License-Identifier: GPL-2.0-only
.PHONY: all firmware offline-test gen2-test display-test mkinitcpio-test packaging-test clean
all: build/cmp40_pcie_speed
	$(MAKE) -C kernel
firmware:
	python3 firmware/prepare.py
build/cmp40_pcie_speed: cmp40_pcie_speed.c
	mkdir -p build
	$(CC) -std=c11 -O2 -Wall -Wextra -Werror cmp40_pcie_speed.c -o $@
build/test_offline: test_offline.c kernel/boot.c kernel/prep.c kernel/layout.c kernel/vbios.c $(wildcard kernel/*.h)
	mkdir -p build
	$(CC) -std=c11 -O2 -Wall -Wextra -Werror test_offline.c kernel/boot.c kernel/prep.c kernel/layout.c kernel/vbios.c -o $@
build/test_display: tests/test_display.c kernel/display.c kernel/display.h
	mkdir -p build
	$(CC) -std=c11 -O2 -Wall -Wextra -Werror tests/test_display.c kernel/display.c -o $@
display-test: build/test_display
	./build/test_display
	python3 tests/run_display_vbios.py
gen2-test:
	python3 tests/run_gen2.py
	python3 tests/run_helpers.py
mkinitcpio-test:
	python3 tests/run_mkinitcpio.py
packaging-test:
	python3 tests/run_packaging.py
offline-test: build/test_offline build/cmp40_pcie_speed display-test gen2-test mkinitcpio-test packaging-test
	cd build && ./test_offline $(if $(ROM),"$(abspath $(ROM))")
clean:
	$(MAKE) -C kernel clean
	rm -f build/cmp40_pcie_speed build/test_offline build/test_display
