ROOT_DIR := $(CURDIR)
SOURCE_DIR := ${ROOT_DIR}/src
SOURCES := $(shell find src -type f -name '*.go')
BUILD_DIR := ${ROOT_DIR}/bin
DISTRIBUTION_DIR := ${ROOT_DIR}/distribution

BINARY=sol
VERSION=2.0.0
VERSION_LABEL=SNAPSHOT
VERSION_NAME=

# Released platforms, as <GOOS>_<GOARCH>
PLATFORMS=linux_amd64 linux_386 linux_arm64 linux_arm windows_amd64 windows_386 darwin_amd64 darwin_arm64

LDFLAGS=-trimpath -ldflags "-s -w -X github.com/SR-G/sul.BuildVersion=${VERSION} -X github.com/SR-G/sul.BuildVersionLabel=${VERSION_LABEL} -X github.com/SR-G/sul.BuildVersionName=${VERSION_NAME}"
LINUX_EXTRA_FLAGS=-tags netgo
CGO_ENABLED=CGO_ENABLED=0

DEFAULT_CONFIGURATION=resources/configuration/default/sol-basic-configuration.json
DEV_CONFIGURATION=resources/configuration/dev/sol-local-development-configuration.json

.PHONY: get-version clean build conf run mod format test race lint version nm install distribution help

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

run: build ## [DEV] Run the binary with the DEV configuration (warning, /sleep really suspends the host)
	${BUILD_DIR}/${BINARY} -c ${DEV_CONFIGURATION}

mod: ## [DEV] Update go modules
	cd ${SOURCE_DIR}
	go mod tidy

format: ## [DEV] Format code
	gofmt -w ${SOURCES}

test: ## [DEV] Run all tests
	cd ${SOURCE_DIR}
	go test ./...

race: ## [DEV] Run tests with the race detector
	cd ${SOURCE_DIR}
	go test -race ./...

lint: ## [DEV] Run go vet for every supported system
	cd ${SOURCE_DIR}
	for os in linux windows darwin; do
		GOOS=$$os go vet ./...
	done

version: build ## [DEV] Extract the version (in go resources way) from binary
	go version -m ${BUILD_DIR}/${BINARY}

nm: ## [DEV] Analyze symbols in binary (need to remove LDFLAGS -s -w)
	go tool nm ${BUILD_DIR}/${BINARY}

install: clean ## [RELEASE] Build the release binaries for all platforms
	cd ${SOURCE_DIR}
	for platform in ${PLATFORMS}; do
		os=$${platform%_*}
		arch=$${platform#*_}
		ext=
		flags=
		case $$os in
			windows) ext=.exe ;;
			linux) flags="${LINUX_EXTRA_FLAGS}" ;;
		esac
		echo "Building $$platform"
		${CGO_ENABLED} GOOS=$$os GOARCH=$$arch go build ${LDFLAGS} $$flags -o ${BUILD_DIR}/$$platform/${BINARY}$$ext .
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
		cp ${BUILD_DIR}/$$platform/* resources/script/$$os/* ${BUILD_DIR}/archives/$$name/
		cp ${DEFAULT_CONFIGURATION} ${BUILD_DIR}/archives/$$name/${BINARY}.json
		case $$os in
			windows) (cd ${BUILD_DIR}/archives && zip -q -r -9 -X ${DISTRIBUTION_DIR}/$$name.zip $$name) ;;
			*) tar -czf ${DISTRIBUTION_DIR}/$$name.tar.gz --owner=0 --group=0 --numeric-owner -C ${BUILD_DIR}/archives $$name ;;
		esac
	done

help: ## [HELP] Display commands defined in this makefile
	@sed \
		-e '/^[a-zA-Z0-9_\-]*:.*##/!d' \
		-e 's/:.*##\s*/:/' \
		-e 's/^\(.\+\):\(.*\)/$(shell tput setaf 6)\1$(shell tput sgr0):\2/' \
		$(MAKEFILE_LIST) | sort | column -c2 -t -s :
