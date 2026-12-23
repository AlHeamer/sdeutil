package meta

import "time"

const SdeRootUrl = "https://sde.evetech.net/"

// SdeRoot represents the JSON data provided at SdeRootUrl.
type SdeRoot struct {
	Tenants []TenantMetadata `json:"tenants"`
}

// TenantMetadata contains the name and url of each tenant in SdeRoot.
type TenantMetadata struct {
	Name      string `json:"name"`
	TenantUrl string `json:"tenantUrl"`
}

// TenantEntry contains the data provided at SdeRootUrl/<TenantName>/.
type TenantEntry struct {
	LatestUrl string            `json:"latestUrl"`
	Releases  []ReleaseMetadata `json:"releases"`
}

// ReleaseMetadata contains the release name and url for each release provided
// by TenantEntry.
type ReleaseMetadata struct {
	Release    string `json:"release"`
	ReleaseUrl string `json:"releaseUrl"`
}

// ReleaseEntry contains the data provided at
// SdeRootUrl/<TenantName>/<ReleaseID>/.
type ReleaseEntry struct {
	Release     string                  `json:"release"`
	BuildNumber int64                   `json:"buildNumber"`
	ReleaseDate time.Time               `json:"releaseDate"`
	Tables      map[string]ReleaseTable `json:"tables"`
}

// ReleaseTable contains the requisite version, and metadata for each table.
type ReleaseTable struct {
	Version     string                   `json:"version"`
	FlatBuffers TableFlatBuffersMetadata `json:"flatbuffers"`
	Jsonl       TableJsonlMetadata       `json:"jsonl"`
	Record      TableRecordMetadata      `json:"record"`
}

type TableFlatBuffersMetadata struct {
	BinaryUrl       string `json:"binaryUrl"`       // FlatBuffers binary data containing all records for this table.
	SchemaUrl       string `json:"schemaUrl"`       // FlatBuffers schema describing the binary data.
	BinarySchemaUrl string `json:"binarySchemaUrl"` // FlatBuffers binary schema.
}

type TableJsonlMetadata struct {
	Url             string `json:"url"`             // Contains all records for this table in JSONL format
	RecordSchemaUrl string `json:"recordSchemaUrl"` // json-schema data describing a single record.
}

type TableRecordMetadata struct {
	UrlTemplate string `json:"urlTemplate"` // `{key}` should be replaced with an actual value.
	SchemaUrl   string `json:"schemaUrl"`   // json-schema data describing a single record.
	ExampleUrl  string `json:"exampleUrl"`  // Example URL using the template.
}

// SchemaChangelog is a partial object used to scan the build and date of the
// most recent release where a schema change occurred.
// To read the _schemaChangelog table normally, use
// _schemaChangelog.SchemaChangelogT after generating FlatBuffers files.
type SchemaChangelog struct {
	AfterBuildNumber int64  `json:"afterBuildNumber"`
	Date             string `json:"date"`
}
