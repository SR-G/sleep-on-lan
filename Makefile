ROOT_DIR := $(CURDIR)
SOURCE_DIR := ${ROOT_DIR}/src
SOURCES := $(shell find src -type f -name '*.go')
BUILD_DIR := ${ROOT_DIR}/bin
DISTRIBUTION_DIR := ${ROOT_DIR}/distribution

BINARY=sol
VERSION=2.0.0
VERSION_LABEL=SNAPSHOT
VERSION_NAME=

# Released platforms, as <GOOS>_<GOARCH>. Exception : windows7 is windows, built with the patched go below
PLATFORMS=linux_amd64 linux_386 linux_arm64 linux_arm windows_amd64 windows_386 darwin_amd64 darwin_arm64 windows7_amd64 windows7_386

# Official go needs Windows 10 or later. This patched one (https://github.com/thongtech/go-legacy-win7) also targets Windows 7, 8 and 8.1.
# The checksum is in the description of each of its releases : always change both values together
LEGACY_GO_VERSION=1.27.5-1
LEGACY_GO_SHA256=7cecb13530157e53ebce99b911651f308affce166160b8d4013213ef78f9c3bf
LEGACY_GO_URL=https://github.com/thongtech/go-legacy-win7/releases/download/v${LEGACY_GO_VERSION}/go-legacy-win7-${LEGACY_GO_VERSION}.linux_amd64.tar.gz
LEGACY_GO_DIR=${ROOT_DIR}/.cache/go-legacy-win7-${LEGACY_GO_VERSION}
# Own GOCACHE : both go may report the same version, and would then share compiled objects. GOTOOLCHAIN : never replaced by an official go
LEGACY_GO_ENV=GOROOT=${LEGACY_GO_DIR} GOTOOLCHAIN=local GOCACHE=${ROOT_DIR}/.cache/go-build-legacy

LDFLAGS=-trimpath -ldflags "-s -w -X github.com/SR-G/sul.BuildVersion=${VERSION} -X github.com/SR-G/sul.BuildVersionLabel=${VERSION_LABEL} -X github.com/SR-G/sul.BuildVersionName=${VERSION_NAME}"
LINUX_EXTRA_FLAGS=-tags netgo
CGO_ENABLED=CGO_ENABLED=0

DEFAULT_CONFIGURATION=resources/configuration/default/sol-basic-configuration.json
DEV_CONFIGURATION=resources/configuration/dev/sol-local-development-configuration-with-https.json
DEV_TLS=resources/configuration/dev/sol-tls.pem

.PHONY: get-version clean build conf run mod generate format test race lint version nm legacy-go install distribution help

.ONESHELL: # Applies to every targets in the file!

# With .ONESHELL, a failing line is ignored unless the shell runs with -e
.SHELLFLAGS := -ec

get-version: ## [DEV] Display the current version
	@echo "v${VERSION}-${VERSION_LABEL}"

clean: ## [DEV] Clean everything
	rm -rf ${BUILD_DIR} ${DISTRIBUTION_DIR}

build: clean ## [DEV] Quick compile the binary for the current platform
	mkdir -p ${BUILD_DIR}
	cd ${SOURCE_DIR}
	${CGO_ENABLED} go build ${LDFLAGS} -o ${BUILD_DIR}/${BINARY} .

conf: ## [DEV] Copy the DEV configuration next to the binary (after a build)
	mkdir -p ${BUILD_DIR}
	cp ${DEV_CONFIGURATION} ${BUILD_DIR}/${BINARY}.json
	# Keeps the certificate already installed on the clients, as clean deletes the one of the previous build
	if [ -f ${DEV_TLS} ]; then cp -p ${DEV_TLS} ${BUILD_DIR}/sol-tls.pem; fi

run: build ## [DEV] Run the binary with the DEV configuration (warning, /sleep really suspends the host)
	${BUILD_DIR}/${BINARY} -c ${DEV_CONFIGURATION}

mod: ## [DEV] Update go modules
	cd ${SOURCE_DIR}
	go mod tidy

generate: ## [DEV] Update the command line options in README.md
	cd ${SOURCE_DIR}
	go generate ./...

format: ## [DEV] Format code
	gofmt -w ${SOURCES}

test: ## [DEV] Run all tests
	cd ${SOURCE_DIR}
	go test ./...

race: ## [DEV] Run tests with the race detector
	cd ${SOURCE_DIR}
	go test -race ./...

# Same settings as the release builds, in order to share their compiled packages
lint: ## [DEV] Run go vet for every supported system
	cd ${SOURCE_DIR}
	for os in linux windows darwin; do
		flags=
		if [ $$os = linux ]; then flags="${LINUX_EXTRA_FLAGS}"; fi
		${CGO_ENABLED} GOOS=$$os go vet -trimpath $$flags ./...
	done

version: build ## [DEV] Extract the version (in go resources way) from binary
	go version -m ${BUILD_DIR}/${BINARY}

nm: ## [DEV] Analyze symbols in binary (need to remove LDFLAGS -s -w)
	go tool nm ${BUILD_DIR}/${BINARY}

legacy-go: ## [RELEASE] Download the patched go used for Windows 7 (once, in .cache/)
	@if [ -x ${LEGACY_GO_DIR}/bin/go ]; then exit 0; fi
	if [ "$$(uname -s)-$$(uname -m)" != Linux-x86_64 ]; then
		echo "The windows7 platforms can only be built from linux/amd64 : define PLATFORMS without them" >&2
		exit 1
	fi
	mkdir -p ${LEGACY_GO_DIR}.partial
	echo "Downloading ${LEGACY_GO_URL}"
	curl -fsSL --retry 3 -o ${LEGACY_GO_DIR}.tar.gz ${LEGACY_GO_URL}
	echo "${LEGACY_GO_SHA256}  ${LEGACY_GO_DIR}.tar.gz" | sha256sum -c -
	tar -xzf ${LEGACY_GO_DIR}.tar.gz -C ${LEGACY_GO_DIR}.partial --strip-components=2 # ./go-legacy-win7/
	test -x ${LEGACY_GO_DIR}.partial/bin/go
	mv ${LEGACY_GO_DIR}.partial ${LEGACY_GO_DIR}

install: clean $(if $(findstring windows7,${PLATFORMS}),legacy-go) ## [RELEASE] Build the release binaries for all platforms
	cd ${SOURCE_DIR}
	for platform in ${PLATFORMS}; do
		os=$${platform%_*}
		arch=$${platform#*_}
		ext=
		flags=
		go=go
		case $$os in
			windows) ext=.exe ;;
			windows7) os=windows; ext=.exe; go="env ${LEGACY_GO_ENV} ${LEGACY_GO_DIR}/bin/go" ;;
			linux) flags="${LINUX_EXTRA_FLAGS}" ;;
		esac
		echo "Building $$platform"
		${CGO_ENABLED} GOOS=$$os GOARCH=$$arch $$go build ${LDFLAGS} $$flags -o ${BUILD_DIR}/$$platform/${BINARY}$$ext .
		go version -m ${BUILD_DIR}/$$platform/${BINARY}$$ext | grep -q "GOOS=$$os$$"
		go version -m ${BUILD_DIR}/$$platform/${BINARY}$$ext | grep -q "GOARCH=$$arch$$"
	done

distribution: install ## [RELEASE] Create the release files in distribution/ (binaries for linux, archives for windows and macOS)
	mkdir -p ${DISTRIBUTION_DIR}
	for platform in ${PLATFORMS}; do
		os=$${platform%_*}
		name=${BINARY}-$$os-$${platform#*_}
		if [ $$os = linux ]; then
			cp ${BUILD_DIR}/$$platform/${BINARY} ${DISTRIBUTION_DIR}/$$name
			continue
		fi
		mkdir -p ${BUILD_DIR}/archives/$$name
		cp -r ${BUILD_DIR}/$$platform/* resources/script/$${os%7}/* ${BUILD_DIR}/archives/$$name/
		cp ${DEFAULT_CONFIGURATION} ${BUILD_DIR}/archives/$$name/${BINARY}.json
		case $$os in
			windows*) (cd ${BUILD_DIR}/archives && zip -q -r -9 -X ${DISTRIBUTION_DIR}/$$name.zip $$name) ;;
			*) tar -czf ${DISTRIBUTION_DIR}/$$name.tar.gz --owner=0 --group=0 --numeric-owner -C ${BUILD_DIR}/archives $$name ;;
		esac
	done

help: ## [HELP] Display commands defined in this makefile
	@sed \
		-e '/^[a-zA-Z0-9_\-]*:.*##/!d' \
		-e 's/:.*##\s*/:/' \
		-e 's/^\(.\+\):\(.*\)/$(shell tput setaf 6)\1$(shell tput sgr0):\2/' \
		$(MAKEFILE_LIST) | sort | column -c2 -t -s :
