package main

import (
	"testing"

	"github.com/AlHeamer/sdeutil/sde/_sde"
)

/*
func TestSchemaChangedTable(t *testing.T) {
	buf := make([]byte, 128)
	_ = _schemaChangelog.GetRootAsChangedTable(buf, 0)
}

func TestChangesTable(t *testing.T) {
	buf := make([]byte, 128)
	_ = _changes.GetRootAsTable(buf, 0)
}

*/

func TestStructVisibility(t *testing.T) {
	buf := make([]byte, 128)
	sde := _sde.GetRootAs_sde(buf, 0)
	_ = sde
}
