VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null | sed 's/^v//')
PREFIX  ?= /usr/local
BINDIR   = $(PREFIX)/bin
LIBDIR   = $(PREFIX)/lib
DATADIR  = $(PREFIX)/share

export CGO_ENABLED = 0

.PHONY: build test test-openrgb install package clean

build:
	go build -trimpath -ldflags "-s -w -X main.version=$(VERSION) -X main.windowScript=$(DATADIR)/possum/possum-settings.py" -o build/possum ./cmd/possum
	sed 's|@BINDIR@|$(BINDIR)|' packaging/desktop/possum.desktop > build/possum.desktop
	sed 's|@BINDIR@|$(BINDIR)|' packaging/desktop/possum-settings.desktop > build/possum-settings.desktop
	sed 's|@BINDIR@|$(BINDIR)|' packaging/systemd/possum.service > build/possum.service

test:
	go vet ./...
	go test ./...

# Uses the pretend devices that OpenRGB has for debugging.
test-openrgb:
	POSSUM_TEST_OPENRGB=1 go test -count=1 ./internal/app ./internal/openrgb

install: build
	install -Dm755 build/possum "$(DESTDIR)$(BINDIR)/possum"
	install -Dm644 build/possum.desktop "$(DESTDIR)$(DATADIR)/applications/possum.desktop"
	install -Dm644 build/possum-settings.desktop "$(DESTDIR)$(DATADIR)/applications/possum-settings.desktop"
	install -Dm644 gui/possum-settings.py "$(DESTDIR)$(DATADIR)/possum/possum-settings.py"
	install -Dm644 gui/Main.qml "$(DESTDIR)$(DATADIR)/possum/Main.qml"
	install -Dm644 build/possum.service "$(DESTDIR)$(LIBDIR)/systemd/user/possum.service"
	install -Dm644 packaging/desktop/possum.svg "$(DESTDIR)$(DATADIR)/icons/hicolor/scalable/apps/possum.svg"
	install -Dm644 packaging/udev/60-possum.rules "$(DESTDIR)$(LIBDIR)/udev/rules.d/60-possum.rules"
	install -Dm644 LICENSE "$(DESTDIR)$(DATADIR)/licenses/possum/LICENSE"

# Builds an Arch package of the last commit into build/. The PKGBUILD is copied
# because makepkg writes the version into it.
package:
	rm -rf build/aur
	mkdir -p build
	cp -r packaging/aur build/aur
	cd build/aur && POSSUM_SOURCE="file://$(CURDIR)" PKGDEST="$(CURDIR)/build" makepkg --force
	rm -rf build/aur

clean:
	rm -rf build
