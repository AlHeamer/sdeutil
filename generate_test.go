package main

import (
	"testing"

	"github.com/AlHeamer/sdeutil/sde/_changes"
	"github.com/AlHeamer/sdeutil/sde/_schemaChangelog"
)

func TestSchemaChangedTable(t *testing.T) {
	buf := make([]byte, 128)
	_ = _schemaChangelog.GetRootAsChangedTable(buf, 0)
}

func TestChangesTable(t *testing.T) {
	buf := make([]byte, 128)
	_ = _changes.GetRootAsTable(buf, 0)
}
