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

	client := &http.Client{
		Timeout: 10 * time.Second,
	}

	req, err := http.NewRequest(http.MethodGet, sdeUrl, nil)
	if err != nil {
		return fmt.Errorf("error building sde request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("error requesting sde: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("sde request not OK: %s", resp.Status)
	}

	j := make(map[string]any, 3)
	if err = json.UnmarshalRead(resp.Body, &j); err != nil {
		return fmt.Errorf("error unmarshalling sde response: %w", err)
	}

	tenants, ok := j["tenants"].([]any)
	if !ok {
		return fmt.Errorf("tenant not found in response: %v", reflect.TypeOf(j))
	}

	var tenantUrl string
	var validTenants []string
	for _, t := range tenants {
		tt := t.(map[string]any)
		validTenants = append(validTenants, tt["name"].(string))
		if tt["name"] == *tenant {
			tenantUrl = tt["tenantUrl"].(string)
			break
		}
	}

	if tenantUrl == "" {
		return fmt.Errorf("tenant %s not found in response. Valid tenants are:\n\t%s", *release, strings.Join(validTenants, "\n\t"))
	}

	if req, err = http.NewRequest(http.MethodGet, tenantUrl, nil); err != nil {
		return fmt.Errorf("error building tenant request: %w", err)
	}

	if resp, err = client.Do(req); err != nil {
		return fmt.Errorf("error requesting tenant: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("tenant request not OK: %s", resp.Status)
	}

	j = make(map[string]any, 3)
	if err = json.UnmarshalRead(resp.Body, &j); err != nil {
		return fmt.Errorf("error unmarshalling tenant response: %w", err)
	}

	var releaseUrl string
	validReleases := []string{"latest"}
	if *release == defaultRelease {
		releaseUrl = j["latestUrl"].(string)
	} else {
		releases, ok := j["releases"].([]any)
		if !ok {
			return fmt.Errorf("releases not found in response")
		}

		for _, r := range releases {
			rr := r.(map[string]any)
			validReleases = append(validReleases, rr["release"].(string))
			if rr["release"].(string) == *release {
				releaseUrl = rr["releaseUrl"].(string)
				break
			}
		}
	}

	if releaseUrl == "" {
		return fmt.Errorf("release %s not found in response. Valid releases are:\n\t%s", *release, strings.Join(validReleases, "\n\t"))
	}

	if req, err = http.NewRequest(http.MethodGet, releaseUrl, nil); err != nil {
		return fmt.Errorf("error building release request: %w", err)
	}

	if resp, err = client.Do(req); err != nil {
		return fmt.Errorf("error requesting release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("release request not OK: %s", resp.Status)
	}

	j = make(map[string]any)
	if err = json.UnmarshalRead(resp.Body, &j); err != nil {
		return fmt.Errorf("error unmarshalling release response: %w", err)
	}

	versionMap := make(map[string]string)
	buildNumber := j["buildNumber"].(float64)
	releaseDate, err := time.Parse(time.RFC3339, j["releaseDate"].(string))
	if err != nil {
		return fmt.Errorf("error parsing release date: %w", err)
	}

	verFile, err := os.OpenFile(*tenant+".csv", os.O_CREATE|os.O_RDWR, 0644)
	if err != nil {
		return err
	}
	defer verFile.Close()

	reader := csv.NewReader(verFile)
	var pad int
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

	buildNumStr := strconv.FormatFloat(buildNumber, 'f', -1, 64)
	if versionMap["buildNumber"] == buildNumStr && !*force {
		logger.Printf("the current version matches the requested release %s@%s", *tenant, j["release"].(string))
		return nil
	}

	tableData := j["tables"].(map[string]any)
	for name, table := range tableData {
		t := table.(map[string]any)
		ver := t["version"].(string)
		if versionMap[name] == ver && !*force {
			continue
		}

		pad = max(pad, len(name))
		logger.Printf("downloading %*s %s", -pad, name, ver)

		versionMap[name] = ver
		fb := t["flatbuffers"].(map[string]any)
		if req, err = http.NewRequest(http.MethodGet, fb["schemaUrl"].(string), nil); err != nil {
			return fmt.Errorf("error creating schema request for %s: %w", name, err)
		}

		if resp, err = client.Do(req); err != nil {
			return fmt.Errorf("error downloading schema %s: %w", name, err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("response not OK for schema %s: %s", name, resp.Status)
		}

		if err = os.MkdirAll(filepath.Join("schema"), 0755); err != nil {
			return fmt.Errorf("error creating schema directory: %w", err)
		}

		file, err := os.OpenFile(filepath.Join("schema", name+".fbs"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
		if err != nil {
			return fmt.Errorf("error opening file for schema write: %w", err)
		}
		defer file.Close()

		if _, err = io.Copy(file, resp.Body); err != nil {
			return fmt.Errorf("error writing to schema file: %w", err)
		}

		_ = file.Close()
		_ = resp.Body.Close()
	}

	if _, err = verFile.Seek(0, 0); err != nil {
		return fmt.Errorf("error rewinding version file: %w", err)
	}
	if err = verFile.Truncate(0); err != nil {
		return fmt.Errorf("error truncating version file: %w", err)
	}

	w := csv.NewWriter(verFile)
	err = w.WriteAll([][]string{
		{"tenant", *tenant},
		{"release", j["release"].(string)},
		{"buildNumber", buildNumStr},
		{"releaseDate", releaseDate.Format(time.RFC3339)},
	})
	if err != nil {
		return fmt.Errorf("error writing release data to csv: %w", err)
	}

	newKeys := slices.Collect(maps.Keys(tableData))
	slices.Sort(newKeys)
	for _, k := range newKeys {
		_ = w.Write([]string{k, versionMap[k]})
	}
	w.Flush()
	if err = w.Error(); err != nil {
		return fmt.Errorf("error flushing version file: %w", w.Error())
	}

	return nil
}
