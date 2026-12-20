VERSION := $(shell tr -d '[:space:]' < VERSION)
WEB_DIR ?= $(CURDIR)/bin/web-admin

.PHONY: test vet build api admin agent web android release clean

test:
	go test -count=1 ./internal/... ./cmd/admin/... ./cmd/agent/...

vet:
	go vet ./...

api:
	go build -trimpath -o bin/api ./cmd/api

admin:
	go build -trimpath -ldflags "-X main.adminVersion=$(VERSION)" -o bin/admin ./cmd/admin

agent:
	go build -trimpath -ldflags "-X main.cfgVersion=$(VERSION)" -o bin/agent ./cmd/agent

web:
	sh scripts/build-web-admin.sh

android:
	ANDROID_HOME="$${ANDROID_HOME:-/opt/homebrew/share/android-commandlinetools}" sh -c 'if [ -x android-agent/gradlew ]; then ./android-agent/gradlew -p android-agent assembleDebug -PnodunoVersion=$(VERSION); else gradle -p android-agent assembleDebug -PnodunoVersion=$(VERSION); fi'
	mkdir -p bin
	cp -f android-agent/app/build/outputs/apk/debug/app-debug.apk bin/noduno-agent-android.apk

build: api admin agent

release:
	sh scripts/release.sh $(VERSION)

clean:
	rm -rf bin/ dist/ release/
