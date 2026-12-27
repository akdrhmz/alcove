BINARY := alcove

.PHONY: build test vet run demo docker clean check-go

# go.mod pins the patched Go toolchain (go 1.26.12); refuse to build with an
# older local toolchain when GOTOOLCHAIN=local disables the automatic switch.
check-go:
	@v=$$(go env GOVERSION); v=$${v#go}; maj=$${v%%.*}; rest=$${v#*.}; min=$${rest%%.*}; \
	if [ "$$maj" -lt 1 ] || { [ "$$maj" -eq 1 ] && [ "$$min" -lt 26 ]; }; then \
		echo "Go 1.26.12+ gerekli (bulunan: go$$v)"; exit 1; \
	fi

build: check-go
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/alcove

vet:
	go vet ./...

test: vet
	go test -race -v ./...

run: build
	./$(BINARY)

demo: build
	ALCOVE_DEMO=1 ./$(BINARY)

docker:
	docker compose up -d --build

clean:
	rm -f $(BINARY)
