//go:build mage

//mage:multiline

package main

import (
	"bufio"
	"encoding/json/v2"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/AlHeamer/sdeutil/meta"
	"github.com/magefile/mage/mg"
)

const (
	defaultTenant  = "tranquility"
	defaultRelease = "latest"
)

// Download retrieves EVE Online SDE FlatBuffer schemas.
// It writes the build, build date, and changelog version into <tenant>.txt when
// a different changelog version is found.
//
// Download will return exit code 2 if the desired release has the same
// changelog version as <tenant>.txt. This is a valid and good exit condition
// meant to stop the remaining go:generate commands from running.
// An exit code of 1 indicates an actual error has occurred.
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
		pad                    int
		releaseUrl             string
		tenantFileBytes        []byte
		generatedBuild         int64
		generatedDate          string
		generatedSchemaVersion string
	)

	if tenantFileBytes, err = io.ReadAll(tenantFile); err != nil {
		return fmt.Errorf("error reading stored tenant schema version: %w", err)
	}

	if len(tenantFileBytes) > 0 {
		tenantFileSplit := strings.Split(string(tenantFileBytes), ",")
		if generatedBuild, err = strconv.ParseInt(tenantFileSplit[0], 10, 64); err != nil {
			return fmt.Errorf("error parsing stored tenant build number: %w", err)
		}
		generatedDate = tenantFileSplit[1]
		generatedSchemaVersion = tenantFileSplit[2]
	}

	if *tenant == defaultTenant && *release == defaultRelease {
		if releaseUrl, err = url.JoinPath(meta.SdeRootUrl, defaultTenant, defaultRelease); err != nil {
			return fmt.Errorf("error building release url: %w", err)
		}
		releaseUrl += "/"
	} else {
		var (
			tenantList *meta.SdeRoot
			tenantData *meta.TenantEntry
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

	logger.Printf("fetching release %s@%s", *tenant, *release)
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

	var releaseData meta.ReleaseEntry
	if err = json.UnmarshalRead(resp.Body, &releaseData); err != nil {
		return fmt.Errorf("error unmarshalling release response: %w", err)
	}

	// we only care if _schemaChangelog's version changed in order to
	// re-generate new go structs and FlatBuffers files
	changelogTable := releaseData.Tables["_schemaChangelog"]
	newSchemaVersion := changelogTable.Version
	if newSchemaVersion == generatedSchemaVersion {
		return mg.Fatalf(2, "schema version is unchanged in build %d. last schema change %d on %s",
			releaseData.BuildNumber,
			generatedBuild,
			generatedDate)
	}

	// assume we are up to date, and the current build has the new changelog
	diffUrl := strings.Replace(changelogTable.Record.UrlTemplate, "{key}", strconv.FormatInt(releaseData.BuildNumber, 10), 1)
	if req, err = http.NewRequest(http.MethodGet, diffUrl, nil); err != nil {
		return fmt.Errorf("error creating request for schema changelog: %w", err)
	}

	logger.Printf("attempting to fetch schema changelog for build %d", releaseData.BuildNumber)
	if resp, err = client.Do(req); err != nil {
		return fmt.Errorf("error downloading schema changelog: %w", err)
	}
	defer resp.Body.Close()

	var changelog meta.SchemaChangelog
	switch resp.StatusCode {
	case http.StatusOK:
		if err = json.UnmarshalRead(resp.Body, &changelog); err != nil {
			return fmt.Errorf("error unmarshaling schema changelog: %w", err)
		}

	default:
		// current build doesn't have the lastest changelog, grab all as JSON
		if req, err = http.NewRequest(http.MethodGet, changelogTable.Jsonl.Url, nil); err != nil {
			return fmt.Errorf("error creating request for schema changelog list: %w", err)
		}

		logger.Print("latest schema is not included with this build, fetching all schema changelogs")
		if resp, err = client.Do(req); err != nil {
			return fmt.Errorf("error downloading schema changelog list: %w", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("schema changelog list status not OK: %s", resp.Status)
		}

		scan := bufio.NewScanner(resp.Body)
		scan.Split(bufio.ScanLines)
		scan.Buffer(make([]byte, 1024), 1024*1024) // 1MB max buffer
		var line []byte
		for scan.Scan() {
			line = scan.Bytes()
		}

		if scan.Err() != nil {
			return fmt.Errorf("error scanning schema changelog list: %w", scan.Err())
		}

		if err = json.Unmarshal(line, &changelog); err != nil {
			return fmt.Errorf("error unmarshaling schema changelog: %w", err)
		}
	}

	if changelog.AfterBuildNumber == 0 {
		return fmt.Errorf("unable to download schema changelog")
	}

	if err = os.MkdirAll(filepath.Join("schema"), 0755); err != nil {
		return fmt.Errorf("error creating schema directory: %w", err)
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

	if _, err = io.WriteString(tenantFile, fmt.Sprintf("%d,%s,%s", changelog.AfterBuildNumber, changelog.Date, newSchemaVersion)); err != nil {
		return fmt.Errorf("error writing tenant schema version to file: %w", err)
	}

	return nil
}

func getTenants(client *http.Client) (*meta.SdeRoot, error) {
	var (
		req  *http.Request
		resp *http.Response
		err  error
	)

	if req, err = http.NewRequest(http.MethodGet, meta.SdeRootUrl, nil); err != nil {
		return nil, fmt.Errorf("error building sde request: %w", err)
	}

	if resp, err = client.Do(req); err != nil {
		return nil, fmt.Errorf("error requesting sde: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sde request not OK: %s", resp.Status)
	}

	var tenantsData meta.SdeRoot
	if err = json.UnmarshalRead(resp.Body, &tenantsData); err != nil {
		return nil, fmt.Errorf("error unmarshalling sde response: %w", err)
	}

	return &tenantsData, nil
}

func getTenantUrl(tenantList []meta.TenantMetadata, tenantName string) (string, error) {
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

func getTenantMetadata(client *http.Client, tenantUrl string) (*meta.TenantEntry, error) {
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

	var tenantData meta.TenantEntry
	if err = json.UnmarshalRead(resp.Body, &tenantData); err != nil {
		return nil, fmt.Errorf("error unmarshalling tenant response: %w", err)
	}

	return &tenantData, nil
}

func getReleaseUrl(tenantData *meta.TenantEntry, releaseID string) (string, error) {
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
