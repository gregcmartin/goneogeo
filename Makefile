# goneo - a Neo Geo emulator
#
# make            build for the host
# Every build includes the freely redistributable NeoOpenBIOS image.
# make release    build macOS (arm64 + amd64) and Windows (amd64 + arm64)
# make android    build the ARMv7 + ARM64 Android TV APK
# make android-baja  include the Baja Tour homebrew from ../neobaja
# make test       run the normal test suite
# make verify     confirm a clean open-source release build

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
PKG     := ./cmd/goneo
DIST    := dist

.PHONY: all goneo
all: goneo

goneo:
	go build -ldflags '$(LDFLAGS)' -o goneo $(PKG)

.PHONY: release
release: verify
	mkdir -p $(DIST)
	GOOS=darwin  GOARCH=arm64 CGO_ENABLED=1 go build -ldflags '$(LDFLAGS)' -o $(DIST)/goneo-macos-arm64 $(PKG)
	GOOS=darwin  GOARCH=amd64 CGO_ENABLED=1 go build -ldflags '$(LDFLAGS)' -o $(DIST)/goneo-macos-amd64 $(PKG)
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags '$(LDFLAGS)' -o $(DIST)/goneo-windows-amd64.exe $(PKG)
	GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -ldflags '$(LDFLAGS)' -o $(DIST)/goneo-windows-arm64.exe $(PKG)
	@ls -la $(DIST)

# A universal macOS binary, so one file covers Apple Silicon and Intel.
.PHONY: macos-universal
macos-universal: release
	lipo -create -output $(DIST)/goneo-macos $(DIST)/goneo-macos-arm64 $(DIST)/goneo-macos-amd64
	@lipo -info $(DIST)/goneo-macos

.PHONY: android android-baja
android:
	./android/build.sh plain

android-baja:
	./android/build.sh baja

.PHONY: test
test:
	go test ./...

.PHONY: verify
verify:
	test -z "$$(find internal/biosdata/assets -maxdepth 1 -name '*.zip' -print)"
	go test ./...
	go build -ldflags '$(LDFLAGS)' -o goneo $(PKG)

# The CPU conformance suites need the vendored JSON test data under ref/.
.PHONY: conformance
conformance:
	go test ./internal/m68k/ -run TestSuite -timeout 20m -failures 0
	go test ./internal/z80/ -run TestZ80Suite -timeout 30m -failures 0

.PHONY: clean
clean:
	rm -rf goneo $(DIST)
