package main

import (
	"encoding/json/v2"
	"testing"

	"github.com/AlHeamer/sdeutil/sde/_changes"
	"github.com/AlHeamer/sdeutil/sde/_schemaChangelog"
	"github.com/AlHeamer/sdeutil/sde/_sde"
)

// TestStructExported ensures that we successfully renamed the flatbuffer tables
// to the same, capitalized name, and without the leading underscore.
// This test will not compile without the exported structs.
func TestStructExported(t *testing.T) {
	var (
		_ *_sde.Sde // _sde._sde in unmodified flatc-generated code
		_ *_sde.SdeTable
		_ *_changes.Changes
		_ *_changes.ChangesTable
		_ *_schemaChangelog.SchemaChangelog
		_ *_schemaChangelog.SchemaChangelogTable
	)
}

// TestSchemaFieldRename checks that the flatbuffer fields we renamed from
// `table` to `tableName` exist. This was done due to a conflict with the
// generated flatbuffer `Table()` function conflicting with the table field
// accessor of the same name. This test will fail to compile without the
// `tableName` field.
// It also tests JSON marshalling with the original field name.
func TestSchemaFieldRename(t *testing.T) {
	var (
		changedTable _schemaChangelog.ChangedTableT
		table        _changes.TableT
		err          error
		j            = []byte(`{"table":"test"}`)
	)

	err = json.Unmarshal(j, &changedTable)
	if err != nil {
		t.Fatal(err)
	}
	if changedTable.TableName != "test" {
		t.Error("changedTable.TableName does not match expected value")
	}

	err = json.Unmarshal(j, &table)
	if err != nil {
		t.Fatal(err)
	}
	if table.TableName != "test" {
		t.Error("table.TableName does not match expected value")
	}
}
