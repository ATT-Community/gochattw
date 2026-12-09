BINARY := gochattw

.PHONY: all build test vet fmt install clean

all: build

build:
	go build -o $(BINARY) .

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

install:
	go install .

clean:
	rm -f $(BINARY)
