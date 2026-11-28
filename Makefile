.PHONY: frontend build-desktop build-server release-windows test docker clean

frontend:
	cd frontend && npm ci && npm run build

build-desktop: frontend
	mkdir -p dist
	go build -trimpath -ldflags="-s -w -H windowsgui" -tags "desktop,production" -o dist/ytb-dl-desktop.exe ./cmd/desktop

build-server: frontend
	mkdir -p dist
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -tags server -o dist/ytb-dl-server ./cmd/server

release-windows:
	cmd /c build_release.bat

test:
	go test ./...

docker:
	docker build -t ghcr.io/sandystar/ytb_dl_tool:latest .

clean:
	rm -rf bin build dist frontend/dist
