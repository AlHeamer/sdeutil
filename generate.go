package main

// Download flatbuffer schemas
//go:generate go run cmd/mage/mage.go download

// Build docker image containing flatc from Dockerfile
//go:generate docker build --build-arg VERSION=26.12.11 -t sdeutil-flatc:26.12.11 .

// Replace tables named with _<lowercase letter> with <uppercase letter>
//go:generate docker run --rm -v "${PWD}/schema:/opt/src" sdeutil-flatc:26.12.11 sh -c "sed -i -E 's/([^a-zA-Z0-9.])_([a-z])/\\1\\U\\2/g' /opt/src/*.fbs"

// Replace table field named 'table' with 'tableName'
//go:generate docker run --rm -v "${PWD}/schema:/opt/src" sdeutil-flatc:26.12.11 sh -c "sed -i -E 's/^(\\s+)table:/\\1tableName:/' /opt/src/*.fbs"

// Generate go files from the flatbuffer schemas
//go:generate rm -rf ./sde
//go:generate docker run --rm -v "${PWD}/schema:/opt/src" -v "${PWD}:/opt/dst" sdeutil-flatc:26.12.11 sh -c "/local/bin/flatc --gen-object-api --no-warnings --go -o /opt/dst /opt/src/*.fbs"

// Replace 'tableName' with 'table' in json tags for struct fields that were renamed above
//go:generate docker run --rm -v "${PWD}/sde:/opt/src" sdeutil-flatc:26.12.11 sh -c "sed -i -E 's/json:\"tableName\"/json:\"table\"/' /opt/src/*/*.go"

// Format generated files
//go:generate go fmt ./sde/...
