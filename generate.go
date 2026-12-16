package main

//go:generate go run cmd/mage/mage.go download
//go:generate docker build --build-arg VERSION=26.12.11 -t sdeutil-flatc:26.12.11 .
//go:generate docker run --rm -v "${PWD}/schema:/opt/src" -v "${PWD}:/opt/dst" sdeutil-flatc:26.12.11 sh -c "/local/bin/flatc --gen-object-api --no-warnings --go -o /opt/dst /opt/src/*.fbs"
//go:generate go fmt ./sde/...
