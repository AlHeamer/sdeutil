//go:build mage

//mage:multiline

package main

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	SdeRootUrl     = "https://sde.evetech.net/"
	defaultTenant  = "tranquility"
	defaultRelease = "latest"
)

// SdeRoot represents the json data provided at SdeRootUrl.
type SdeRoot struct {
	Tenants []TenantMetadata `json:"tenants"`
}

// TenantMetadata contains the name and url of each tenant in SdeRoot.
type TenantMetadata struct {
	Name      string `json:"name"`
	TenantUrl string `json:"tenantUrl"`
}

// TenantEntry contains the data provided at SdeRootUrl/<TenantName>.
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
// SdeRootUrl/<TenantName>/<ReleaseID>.
type ReleaseEntry struct {
	Release     string                  `json:"release"`
	BuildNumber float64                 `json:"buildNumber"`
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
	BinaryUrl       string `json:"binaryUrl"`
	SchemaUrl       string `json:"schemaUrl"`
	BinarySchemaUrl string `json:"binarySchemaUrl"`
}

type TableJsonlMetadata struct {
	Url             string `json:"url"`
	RecordSchemaUrl string `json:"recordSchemaUrl"`
}

type TableRecordMetadata struct {
	UrlTemplate string `json:"urlTemplate"`
	SchemaUrl   string `json:"schemaUrl"`
	ExampleUrl  string `json:"exampleUrl"`
}

// Download retrieves EVE Online SDE flatbuffer schemas. It stores the latest
// schema changelog version in <tenant>.txt.
func Download(tenant *string, release *string) error {
	logger := log.New(os.Stdout, "", log.LstdFlags|log.Lshortfile)
	if tenant == nil {
		tenant = new(string)
		*tenant = defaultTenant
	}
	if release == nil {
		release = new(string)
		*release = defaultRelease
	}

	tenantFile, err := os.OpenFile(*tenant+".txt", os.O_CREATE|os.O_RDWR, 0644)
	if err != nil {
		return fmt.Errorf("error opening tenant file: %w", err)
	}
	defer tenantFile.Close()

	var (
		req    *http.Request
		resp   *http.Response
		client = &http.Client{
			Timeout: 10 * time.Second,
		}
		pad                  int
		releaseUrl           string
		tenantSchemaVerBytes []byte
		tenantSchemaVersion  string
	)

	if _, err = tenantFile.Read(tenantSchemaVerBytes); err != nil {
		return fmt.Errorf("error reading stored tenant schema version: %w", err)
	}

	if *tenant == defaultTenant && *release == defaultRelease {
		if releaseUrl, err = url.JoinPath(SdeRootUrl, defaultTenant, defaultRelease); err != nil {
			return fmt.Errorf("error building release url: %w", err)
		}
		releaseUrl += "/"
	} else {
		var (
			tenantList *SdeRoot
			tenantData *TenantEntry
			tenantUrl  string
		)

		if tenantList, err = getTenants(client); err != nil {
			return err
		}

		if tenantUrl, err = getTenantUrl(tenantList.Tenants, *tenant); err != nil {
			return err
		}

		if tenantData, err = getTenantMetadata(client, tenantUrl); err != nil {
			return err
		}

		if releaseUrl, err = getReleaseUrl(tenantData, *release); err != nil {
			return err
		}
	}

	if req, err = http.NewRequest(http.MethodGet, releaseUrl, nil); err != nil {
		return fmt.Errorf("error building release request: %w", err)
	}

	if resp, err = client.Do(req); err != nil {
		return fmt.Errorf("error requesting release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("release request not OK: %s - %s", resp.Status, req.URL.String())
	}

	var releaseData ReleaseEntry
	if err = json.UnmarshalRead(resp.Body, &releaseData); err != nil {
		return fmt.Errorf("error unmarshalling release response: %w", err)
	}

	if err = os.MkdirAll(filepath.Join("schema"), 0755); err != nil {
		return fmt.Errorf("error creating schema directory: %w", err)
	}

	// we only care about _schemaChangelog's version in order to re-generate new
	// go structs and FlatBuffers files
	newSchemaVersion := releaseData.Tables["_schemaChangelog"].Version
	if newSchemaVersion == tenantSchemaVersion {
		logger.Print("schema changelog version is unchanged, nothing to do")
		return nil
	}

	for tableName, table := range releaseData.Tables {
		pad = max(pad, len(tableName))
		logger.Printf("downloading %*s %s", -pad, tableName, table.Version)

		if err = downloadSchema(client, tableName, table.FlatBuffers.SchemaUrl); err != nil {
			return fmt.Errorf("error downloading schema for %s: %w", tableName, err)
		}
	}

	if _, err = tenantFile.Seek(0, 0); err != nil {
		return fmt.Errorf("error rewinding version file: %w", err)
	}
	if err = tenantFile.Truncate(0); err != nil {
		return fmt.Errorf("error truncating version file: %w", err)
	}
	if _, err = io.WriteString(tenantFile, newSchemaVersion); err != nil {
		return fmt.Errorf("error writing tenant schema version to file: %w", err)
	}

	return nil
}

func getTenants(client *http.Client) (*SdeRoot, error) {
	var (
		req  *http.Request
		resp *http.Response
		err  error
	)

	if req, err = http.NewRequest(http.MethodGet, SdeRootUrl, nil); err != nil {
		return nil, fmt.Errorf("error building sde request: %w", err)
	}

	if resp, err = client.Do(req); err != nil {
		return nil, fmt.Errorf("error requesting sde: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sde request not OK: %s", resp.Status)
	}

	var tenantsData SdeRoot
	if err = json.UnmarshalRead(resp.Body, &tenantsData); err != nil {
		return nil, fmt.Errorf("error unmarshalling sde response: %w", err)
	}

	return &tenantsData, nil
}

func getTenantUrl(tenantList []TenantMetadata, tenantName string) (string, error) {
	var tenantUrl string
	var validTenants []string
	for _, tenant := range tenantList {
		if tenant.Name == tenantName {
			tenantUrl = tenant.TenantUrl
			break
		}
		validTenants = append(validTenants, tenant.Name)
	}

	if tenantUrl == "" {
		return "", fmt.Errorf("tenant %s not found in response. Valid tenants are:\n\t%s", tenantName, strings.Join(validTenants, "\n\t"))
	}

	return tenantUrl, nil
}

func getTenantMetadata(client *http.Client, tenantUrl string) (*TenantEntry, error) {
	var (
		err  error
		req  *http.Request
		resp *http.Response
	)

	if req, err = http.NewRequest(http.MethodGet, tenantUrl, nil); err != nil {
		return nil, fmt.Errorf("error building tenant request: %w", err)
	}

	if resp, err = client.Do(req); err != nil {
		return nil, fmt.Errorf("error requesting tenant: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tenant request not OK: %s", resp.Status)
	}

	var tenantData TenantEntry
	if err = json.UnmarshalRead(resp.Body, &tenantData); err != nil {
		return nil, fmt.Errorf("error unmarshalling tenant response: %w", err)
	}

	return &tenantData, nil
}

func getReleaseUrl(tenantData *TenantEntry, releaseID string) (string, error) {
	if releaseID == defaultRelease {
		return tenantData.LatestUrl, nil
	}

	var releaseUrl string
	validReleases := []string{"latest"}
	for _, release := range tenantData.Releases {
		if release.Release == releaseID {
			releaseUrl = release.ReleaseUrl
			break
		}
		validReleases = append(validReleases, release.Release)
	}

	if releaseUrl == "" {
		return "", fmt.Errorf("release %s not found in response. Valid releases are:\n\t%s", releaseID, strings.Join(validReleases, "\n\t"))
	}

	return releaseUrl, nil
}

func downloadSchema(client *http.Client, tableName string, schemaUrl string) error {
	var (
		req  *http.Request
		resp *http.Response
		file *os.File
		err  error
	)

	if req, err = http.NewRequest(http.MethodGet, schemaUrl, nil); err != nil {
		return fmt.Errorf("error creating schema request for %s: %w", tableName, err)
	}

	if resp, err = client.Do(req); err != nil {
		return fmt.Errorf("error downloading schema %s: %w", tableName, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("response not OK for schema %s: %s", tableName, resp.Status)
	}

	if file, err = os.OpenFile(filepath.Join("schema", tableName+".fbs"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644); err != nil {
		return fmt.Errorf("error opening file for schema write: %w", err)
	}
	defer file.Close()

	if _, err = io.Copy(file, resp.Body); err != nil {
		return fmt.Errorf("error writing to schema file: %w", err)
	}

	return nil
}
