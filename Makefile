.PHONY: test build cross
test:
	go test ./...
build:
	CGO_ENABLED=0 go build -o rvq ./cmd/rvq
# pure Go (no cgo): one static binary per platform in dist/
cross:
	@mkdir -p dist
	@for t in linux/amd64 linux/arm64 darwin/arm64 windows/amd64 freebsd/amd64; do \
	  os=$${t%/*}; arch=$${t#*/}; ext=; [ $$os = windows ] && ext=.exe; \
	  echo "build $$t"; CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags '-s -w' -o dist/rvq-$$os-$$arch$$ext ./cmd/rvq || exit 1; \
	done
