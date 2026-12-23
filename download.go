//go:build mage

//mage:multiline

package main

import (
	"encoding/csv"
	"encoding/json/v2"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	sdeUrl         = "https://sde.evetech.net/"
	defaultTenant  = "tranquility"
	defaultRelease = "latest"
)

// Download retrieves EVE Online SDE flatbuffer schemas. It will skip unchanged
// schemas unless passed the -force flag, and stores the latest table versions
// in <tenant>.csv.
func Download(tenant *string, release *string, force *bool) error {
	logger := log.New(os.Stdout, "", log.LstdFlags|log.Lshortfile)
	if tenant == nil {
		tenant = new(string)
		*tenant = defaultTenant
	}
	if release == nil {
		release = new(string)
		*release = defaultRelease
	}
	if force == nil {
		force = new(bool)
		*force = false
	}

	tenantFile, err := os.OpenFile(*tenant+".csv", os.O_CREATE|os.O_RDWR, 0644)
	if err != nil {
		return fmt.Errorf("error opening tenant file: %w", err)
	}
	defer tenantFile.Close()

	var (
		pad        int
		versionMap = make(map[string]string)
		reader     = csv.NewReader(tenantFile)
	)
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("error reading version map: %w", err)
		}

		pad = max(pad, len(row[0]))
		versionMap[row[0]] = row[1]
	}

	var tenantUrl string
	client := &http.Client{
		Timeout: 10 * time.Second,
	}

	if tenantUrl, err = getTenantUrl(client, *tenant, *release); err != nil {
		return err
	}

	var releaseUrl string
	if releaseUrl, err = getReleaseUrl(client, tenantUrl, *release); err != nil {
		return err
	}

	var req *http.Request
	if req, err = http.NewRequest(http.MethodGet, releaseUrl, nil); err != nil {
		return fmt.Errorf("error building release request: %w", err)
	}

	req.Header.Set("If-None-Match", versionMap["ETag"])
	var resp *http.Response
	if resp, err = client.Do(req); err != nil {
		return fmt.Errorf("error requesting release: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK: // noop
	case http.StatusNotModified:
		logger.Printf("response ETag matched that on record for release %s@%s", *tenant, *release)
		return nil
	default:
		return fmt.Errorf("release request not OK: %s", resp.Status)
	}

	releaseData := make(map[string]any)
	if err = json.UnmarshalRead(resp.Body, &releaseData); err != nil {
		return fmt.Errorf("error unmarshalling release response: %w", err)
	}

	if err = os.MkdirAll(filepath.Join("schema"), 0755); err != nil {
		return fmt.Errorf("error creating schema directory: %w", err)
	}

	// we only care about _schemaChangelog's version in order to re-generate new
	// go structs and FlatBuffers files
	releaseTables := releaseData["tables"].(map[string]any)
	if releaseTables["_schemaChangelog"] == versionMap["_schemaChangelog"] {
		logger.Print("schema changelog version is unchanged, nothing to do")
		return nil
	}

	for tableName, table := range releaseTables {
		tableData := table.(map[string]any)
		tableVersion := tableData["version"].(string)
		if versionMap[tableName] == tableVersion && !*force {
			continue
		}

		pad = max(pad, len(tableName))
		logger.Printf("downloading %*s %s", -pad, tableName, tableVersion)
		versionMap[tableName] = tableVersion

		fbData := tableData["flatbuffers"].(map[string]any)
		if err = downloadSchema(client, tableName, fbData["schemaUrl"].(string)); err != nil {
			return fmt.Errorf("error downloading schema for %s: %w", tableName, err)
		}
	}

	if _, err = tenantFile.Seek(0, 0); err != nil {
		return fmt.Errorf("error rewinding version file: %w", err)
	}
	if err = tenantFile.Truncate(0); err != nil {
		return fmt.Errorf("error truncating version file: %w", err)
	}

	w := csv.NewWriter(tenantFile)
	err = w.WriteAll([][]string{
		{"release", releaseData["release"].(string)},
		{"buildNumber", strconv.FormatFloat(releaseData["buildNumber"].(float64), 'f', -1, 64)},
		{"releaseDate", releaseData["releaseDate"].(string)},
		{"ETag", resp.Header.Get("ETag")},
	})
	if err != nil {
		return fmt.Errorf("error writing release data to csv: %w", err)
	}

	tableKeys := slices.Collect(maps.Keys(releaseTables))
	slices.Sort(tableKeys)
	for _, k := range tableKeys {
		_ = w.Write([]string{k, versionMap[k]})
	}
	w.Flush()
	if err = w.Error(); err != nil {
		return fmt.Errorf("error flushing version file: %w", w.Error())
	}

	return nil
}

func getTenantUrl(client *http.Client, tenantID string, releaseID string) (string, error) {
	var (
		req  *http.Request
		resp *http.Response
		err  error
	)

	if req, err = http.NewRequest(http.MethodGet, sdeUrl, nil); err != nil {
		return "", fmt.Errorf("error building sde request: %w", err)
	}

	if resp, err = client.Do(req); err != nil {
		return "", fmt.Errorf("error requesting sde: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("sde request not OK: %s", resp.Status)
	}

	tenantsData := make(map[string]any)
	if err = json.UnmarshalRead(resp.Body, &tenantsData); err != nil {
		return "", fmt.Errorf("error unmarshalling sde response: %w", err)
	}

	tenants, ok := tenantsData["tenants"].([]any)
	if !ok {
		return "", fmt.Errorf("tenant not found in response: %v", reflect.TypeOf(tenantsData))
	}

	var tenantUrl string
	var validTenants []string
	for _, tenant := range tenants {
		tenantData := tenant.(map[string]any)
		validTenants = append(validTenants, tenantData["name"].(string))
		if tenantData["name"] == tenantID {
			tenantUrl = tenantData["tenantUrl"].(string)
			break
		}
	}

	if tenantUrl == "" {
		return "", fmt.Errorf("tenant %s not found in response. Valid tenants are:\n\t%s", releaseID, strings.Join(validTenants, "\n\t"))
	}

	return tenantUrl, nil
}

func getReleaseUrl(client *http.Client, tenantUrl string, releaseID string) (string, error) {
	var (
		err  error
		req  *http.Request
		resp *http.Response
	)

	if req, err = http.NewRequest(http.MethodGet, tenantUrl, nil); err != nil {
		return "", fmt.Errorf("error building tenant request: %w", err)
	}

	if resp, err = client.Do(req); err != nil {
		return "", fmt.Errorf("error requesting tenant: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("tenant request not OK: %s", resp.Status)
	}

	tenantData := make(map[string]any)
	if err = json.UnmarshalRead(resp.Body, &tenantData); err != nil {
		return "", fmt.Errorf("error unmarshalling tenant response: %w", err)
	}

	if releaseID == defaultRelease {
		return tenantData["latestUrl"].(string), nil
	}

	releases, ok := tenantData["releases"].([]any)
	if !ok {
		return "", fmt.Errorf("releases not found in response")
	}

	var releaseUrl string
	validReleases := []string{"latest"}
	for _, release := range releases {
		releaseData := release.(map[string]any)
		validReleases = append(validReleases, releaseData["release"].(string))
		if releaseData["release"].(string) == releaseID {
			releaseUrl = releaseData["releaseUrl"].(string)
			break
		}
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
