package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	maxGeoSiteDataSize = 32 << 20
	maxGeoIPDataSize   = 64 << 20
	maxGeoChecksumSize = 4 << 10
	geoDataReleaseBase = "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/"
)

var (
	geoDataFileNames   = []string{"geosite.dat", "geoip.dat"}
	geoChecksumPattern = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
)

type geoDataSource struct {
	kind        string
	url         string
	checksumURL string
	interval    time.Duration
}

type geoDownload struct {
	name     string
	data     []byte
	checksum string
}

type geoDataManager struct {
	directory string
	sources   map[string]geoDataSource
	client    *http.Client
	now       func() time.Time
}

func defaultGeoDataURL(kind string) string {
	return geoDataReleaseBase + kind + ".dat"
}

func defaultGeoChecksumURL(kind string) string {
	return geoDataReleaseBase + kind + ".dat.sha256sum"
}

func geoDataLimit(name string) int64 {
	if name == "geosite.dat" {
		return maxGeoSiteDataSize
	}
	return maxGeoIPDataSize
}

func parseGeoUpdateInterval(value string) (time.Duration, error) {
	value = strings.TrimSpace(value)
	if value == "0" || strings.EqualFold(value, "off") {
		return 0, nil
	}
	if value == "" {
		return 0, fmt.Errorf("GeoData UpdateInterval must be 0 or at least 1m")
	}
	interval, err := time.ParseDuration(value)
	if err != nil || interval < time.Minute {
		return 0, fmt.Errorf("GeoData UpdateInterval must be 0 or at least 1m")
	}
	return interval, nil
}

func validateGeoHTTPURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && parsed.Host != "" && (parsed.Scheme == "http" || parsed.Scheme == "https")
}

func normalizeGeoDataSource(raw ServerConfigGeoData) (geoDataSource, error) {
	kind := strings.ToLower(strings.TrimSpace(raw.Type))
	if kind != "geosite" && kind != "geoip" {
		return geoDataSource{}, fmt.Errorf("GeoData Type must be geosite or geoip: %s", raw.Type)
	}
	dataURL := strings.TrimSpace(raw.URL)
	if dataURL == "" {
		dataURL = defaultGeoDataURL(kind)
	}
	if !validateGeoHTTPURL(dataURL) {
		return geoDataSource{}, fmt.Errorf("GeoData %s URL must be HTTP(S)", kind)
	}
	checksumURL := strings.TrimSpace(raw.ChecksumURL)
	if checksumURL != "" && !validateGeoHTTPURL(checksumURL) {
		return geoDataSource{}, fmt.Errorf("GeoData %s ChecksumURL must be HTTP(S), or empty to disable verification", kind)
	}
	interval, err := parseGeoUpdateInterval(raw.UpdateInterval)
	if err != nil {
		return geoDataSource{}, err
	}
	return geoDataSource{kind: kind, url: dataURL, checksumURL: checksumURL, interval: interval}, nil
}

func geoDataDirectory() (string, error) {
	path, err := executableGeoDataPath("geosite.dat")
	if err != nil {
		return "", err
	}
	return filepath.Dir(path), nil
}

func newGeoDataManager(directory string, configs []ServerConfigGeoData) (*geoDataManager, error) {
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return nil, fmt.Errorf("create Geo data directory %s: %w", directory, err)
	}
	sources := make(map[string]geoDataSource, len(configs))
	for _, raw := range configs {
		source, err := normalizeGeoDataSource(raw)
		if err != nil {
			return nil, err
		}
		if _, exists := sources[source.kind]; exists {
			return nil, fmt.Errorf("GeoData may define each type only once")
		}
		sources[source.kind] = source
	}
	return &geoDataManager{
		directory: directory,
		sources:   sources,
		client:    &http.Client{Timeout: 45 * time.Second},
		now:       time.Now,
	}, nil
}

func (m *geoDataManager) sourceFor(kind string) (geoDataSource, bool) {
	if source, ok := m.sources[kind]; ok {
		return source, true
	}
	return geoDataSource{kind: kind, url: defaultGeoDataURL(kind), checksumURL: defaultGeoChecksumURL(kind)}, false
}

func (m *geoDataManager) hasSchedule() bool {
	for _, source := range m.sources {
		if source.interval > 0 {
			return true
		}
	}
	return false
}

func (m *geoDataManager) StartScheduler() {
	if !m.hasSchedule() {
		return
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			if _, err := m.Update(context.Background(), true); err != nil {
				log.Printf("Geo data update failed: %v", err)
			}
			<-ticker.C
		}
	}()
}

func geoDataManualHint() string {
	return "Run `TcpRoute2 -config <path> -update-geo` to download the verified pair automatically, " +
		"or manually download geosite.dat, geoip.dat and their .sha256sum files from " +
		"https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/ and place them beside the TcpRoute2 executable."
}

func prepareGeoData(configs []ServerConfigGeoData) (*geoDataManager, error) {
	directory, err := geoDataDirectory()
	if err != nil {
		return nil, err
	}
	manager, err := newGeoDataManager(directory, configs)
	if err != nil {
		return nil, err
	}
	missing := false
	for _, name := range geoDataFileNames {
		if _, err := os.Stat(filepath.Join(directory, name)); errors.Is(err, os.ErrNotExist) {
			missing = true
		} else if err != nil {
			return nil, fmt.Errorf("inspect Geo data %s: %w", name, err)
		}
	}
	if missing {
		if _, err := manager.Update(context.Background(), false); err != nil {
			return nil, fmt.Errorf("Geo data is missing or unavailable: %v\n%s", err, geoDataManualHint())
		}
	}
	return manager, nil
}

func updateGeoDataCLI(configs []ServerConfigGeoData) error {
	directory, err := geoDataDirectory()
	if err != nil {
		return err
	}
	manager, err := newGeoDataManager(directory, configs)
	if err != nil {
		return err
	}
	updated, err := manager.Update(context.Background(), false)
	if err != nil {
		return fmt.Errorf("Geo data update failed: %w\n%s", err, geoDataManualHint())
	}
	if updated {
		fmt.Println("Geo data updated")
	} else {
		fmt.Println("Geo data is already configured without pending changes")
	}
	return nil
}

func (m *geoDataManager) Update(ctx context.Context, onlyIfDue bool) (bool, error) {
	downloads := make([]geoDownload, 0, len(geoDataFileNames))
	for _, name := range geoDataFileNames {
		kind := strings.TrimSuffix(name, ".dat")
		source, configured := m.sourceFor(kind)
		if onlyIfDue {
			if !configured || source.interval <= 0 {
				continue
			}
			if info, err := os.Stat(filepath.Join(m.directory, name)); err == nil && m.now().Sub(info.ModTime()) < source.interval {
				continue
			}
		}
		data, err := m.download(ctx, source.url, geoDataLimit(name))
		if err != nil {
			return false, fmt.Errorf("download %s: %w", name, err)
		}
		hash := sha256.Sum256(data)
		checksum := hex.EncodeToString(hash[:])
		if source.checksumURL != "" {
			checksumData, err := m.download(ctx, source.checksumURL, maxGeoChecksumSize)
			if err != nil {
				return false, fmt.Errorf("download %s checksum: %w", name, err)
			}
			fields := strings.Fields(string(checksumData))
			if len(fields) == 0 || !geoChecksumPattern.MatchString(fields[0]) {
				return false, fmt.Errorf("invalid checksum response for %s", name)
			}
			expected := strings.ToLower(fields[0])
			if subtle.ConstantTimeCompare([]byte(expected), []byte(checksum)) != 1 {
				return false, fmt.Errorf("checksum mismatch for %s", name)
			}
			checksum = expected
		}
		downloads = append(downloads, geoDownload{name: name, data: data, checksum: checksum})
	}
	if len(downloads) == 0 {
		return false, nil
	}
	if err := replaceGeoDataFiles(m.directory, downloads); err != nil {
		return false, err
	}
	return true, nil
}

func (m *geoDataManager) download(ctx context.Context, address string, limit int64) ([]byte, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("invalid URL %q", address)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "TcpRoute2")
	response, err := m.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("server returned %s", response.Status)
	}
	if parsed.Scheme == "https" && (response.Request == nil || response.Request.URL == nil || response.Request.URL.Scheme != "https") {
		return nil, fmt.Errorf("HTTPS download redirected to an insecure URL")
	}
	if response.ContentLength > limit {
		return nil, fmt.Errorf("response exceeds %d bytes", limit)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response exceeds %d bytes", limit)
	}
	return data, nil
}

func replaceGeoDataFiles(directory string, downloads []geoDownload) error {
	type backupEntry struct{ destination, backup string }
	var backups []backupEntry
	var installed []string
	rollback := func() {
		for _, path := range installed {
			_ = os.Remove(path)
		}
		for index := len(backups) - 1; index >= 0; index-- {
			_ = os.Rename(backups[index].backup, backups[index].destination)
		}
	}
	backupFile := func(path string) error {
		backup := path + ".bak"
		_ = os.Remove(backup)
		if _, err := os.Stat(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if err := os.Rename(path, backup); err != nil {
			return err
		}
		backups = append(backups, backupEntry{destination: path, backup: backup})
		return nil
	}
	for _, download := range downloads {
		for _, name := range []string{download.name, download.name + ".sha256"} {
			if err := backupFile(filepath.Join(directory, name)); err != nil {
				rollback()
				return fmt.Errorf("prepare Geo data replacement: %w", err)
			}
		}
	}
	writeFile := func(name string, data []byte) error {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
		installed = append(installed, path)
		return nil
	}
	for _, download := range downloads {
		if err := writeFile(download.name, download.data); err != nil {
			rollback()
			return fmt.Errorf("write Geo data %s: %w", download.name, err)
		}
		if err := writeFile(download.name+".sha256", []byte(download.checksum)); err != nil {
			rollback()
			return fmt.Errorf("write Geo data checksum %s: %w", download.name, err)
		}
	}
	for _, backup := range backups {
		_ = os.Remove(backup.backup)
	}
	return nil
}
