VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null | sed 's/^v//')
PREFIX  ?= /usr/local
BINDIR   = $(PREFIX)/bin
LIBDIR   = $(PREFIX)/lib
DATADIR  = $(PREFIX)/share

export CGO_ENABLED = 0

.PHONY: build test install package clean

build:
	go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o build/possum ./cmd/possum
	sed 's|@BINDIR@|$(BINDIR)|' packaging/desktop/possum.desktop > build/possum.desktop
	sed 's|@BINDIR@|$(BINDIR)|' packaging/systemd/possum.service > build/possum.service

test:
	go vet ./...
	go test ./...

install: build
	install -Dm755 build/possum "$(DESTDIR)$(BINDIR)/possum"
	install -Dm644 build/possum.desktop "$(DESTDIR)$(DATADIR)/applications/possum.desktop"
	install -Dm644 build/possum.service "$(DESTDIR)$(LIBDIR)/systemd/user/possum.service"
	install -Dm644 packaging/desktop/possum.svg "$(DESTDIR)$(DATADIR)/icons/hicolor/scalable/apps/possum.svg"
	install -Dm644 packaging/udev/60-possum.rules "$(DESTDIR)$(LIBDIR)/udev/rules.d/60-possum.rules"
	install -Dm644 LICENSE "$(DESTDIR)$(DATADIR)/licenses/possum/LICENSE"

# Builds an Arch package of the last commit into build/.
package:
	mkdir -p build
	cd packaging/aur && POSSUM_SOURCE="file://$(CURDIR)" BUILDDIR=/tmp/possum-makepkg SRCDEST=/tmp/possum-makepkg \
		PKGDEST="$(CURDIR)/build" makepkg --force --cleanbuild --clean

clean:
	rm -rf build
