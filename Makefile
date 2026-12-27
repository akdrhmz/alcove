BINARY := alcove

.PHONY: build test vet run demo docker clean check-go

# go.mod pins the patched Go toolchain (go 1.26.12); refuse to build with an
# older local toolchain when GOTOOLCHAIN=local disables the automatic switch.
check-go:
	@v=$$(go env GOVERSION 2>/dev/null); v=$${v#go}; \
	maj=$${v%%.*}; rest=$${v#*.}; [ "$$rest" = "$$v" ] && rest=""; \
	min=$${rest%%.*}; rest2=$${rest#*.}; [ "$$rest2" = "$$rest" ] && rest2=""; \
	patch=$${rest2%%[!0-9]*}; patch=$${patch:-0}; \
	case "$$maj" in ""|*[!0-9]*) echo "Go 1.26.12+ gerekli (bulunan: $${v:-yok})"; exit 1;; esac; \
	case "$$min" in ""|*[!0-9]*) echo "Go 1.26.12+ gerekli (bulunan: go$$v)"; exit 1;; esac; \
	case "$$patch" in ""|*[!0-9]*) echo "Go 1.26.12+ gerekli (bulunan: go$$v)"; exit 1;; esac; \
	if [ "$$maj" -lt 1 ] || { [ "$$maj" -eq 1 ] && [ "$$min" -lt 26 ]; } || { [ "$$maj" -eq 1 ] && [ "$$min" -eq 26 ] && [ "$$patch" -lt 12 ]; }; then \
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
	mkdir -p data
	ALCOVE_UID=$${ALCOVE_UID:-$$(id -u)} ALCOVE_GID=$${ALCOVE_GID:-$$(id -g)} \
	  DOCKER_GID=$${DOCKER_GID:-$$(stat -c %g /var/run/docker.sock)} docker compose up -d --build

clean:
	rm -f $(BINARY)
