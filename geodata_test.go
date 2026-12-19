package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseGeoUpdateInterval(t *testing.T) {
	for _, value := range []string{"0", "off", "OFF"} {
		interval, err := parseGeoUpdateInterval(value)
		if err != nil || interval != 0 {
			t.Fatalf("parseGeoUpdateInterval(%q) = %v, %v", value, interval, err)
		}
	}
	if interval, err := parseGeoUpdateInterval("1h30m"); err != nil || interval != 90*time.Minute {
		t.Fatalf("1h30m parsed as %v, %v", interval, err)
	}
	for _, value := range []string{"", "30s", "1d"} {
		if _, err := parseGeoUpdateInterval(value); err == nil {
			t.Fatalf("accepted invalid interval %q", value)
		}
	}
}

func TestGeoDataValidation(t *testing.T) {
	valid := []ServerConfigGeoData{
		{Type: "geosite", UpdateInterval: "0"},
		{Type: "geoip", URL: "https://example.test/geoip.dat", UpdateInterval: "off"},
		{Type: "geosite", URL: "http://example.test/geosite.dat", ChecksumURL: "http://example.test/geosite.dat.sha256sum", UpdateInterval: "24h"},
	}
	for _, config := range valid {
		if _, err := normalizeGeoDataSource(config); err != nil {
			t.Fatalf("rejected %+v: %v", config, err)
		}
	}
	invalid := []ServerConfigGeoData{
		{Type: "other"},
		{Type: "geosite", URL: "ftp://example.test/geosite.dat"},
		{Type: "geosite", ChecksumURL: "file:///tmp/checksum"},
		{Type: "geosite", UpdateInterval: "10s"},
	}
	for _, config := range invalid {
		if _, err := normalizeGeoDataSource(config); err == nil {
			t.Fatalf("accepted invalid %+v", config)
		}
	}
	if _, err := newGeoDataManager(t.TempDir(), []ServerConfigGeoData{
		{Type: "geosite", UpdateInterval: "0"},
		{Type: "geosite", UpdateInterval: "24h"},
	}); err == nil {
		t.Fatal("accepted duplicate GeoData type")
	}
}

type geoTestServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []string
	checksum map[string]string
	payload  map[string][]byte
}

func newGeoTestServer(t *testing.T) *geoTestServer {
	t.Helper()
	s := &geoTestServer{
		checksum: map[string]string{},
		payload:  map[string][]byte{},
	}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r.URL.Path)
		s.mu.Unlock()
		name := strings.TrimPrefix(r.URL.Path, "/")
		if strings.HasSuffix(name, ".sha256sum") {
			base := strings.TrimSuffix(name, ".sha256sum")
			s.mu.Lock()
			value, ok := s.checksum[base]
			s.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(value))
			return
		}
		s.mu.Lock()
		value, ok := s.payload[name]
		s.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(value)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *geoTestServer) set(name string, data []byte, withChecksum bool) {
	sum := sha256.Sum256(data)
	checksum := hex.EncodeToString(sum[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	s.payload[name] = data
	if withChecksum {
		s.checksum[name] = checksum + "  " + name
	} else {
		delete(s.checksum, name)
	}
}

func (s *geoTestServer) takeRequests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := append([]string(nil), s.requests...)
	s.requests = nil
	sort.Strings(result)
	return result
}

func TestGeoDataUpdateVerifiesAndReplacesPair(t *testing.T) {
	server := newGeoTestServer(t)
	server.set("geosite.dat", []byte("site-data"), true)
	server.set("geoip.dat", []byte("ip-data"), true)
	directory := t.TempDir()
	manager, err := newGeoDataManager(directory, []ServerConfigGeoData{
		{Type: "geosite", URL: server.URL + "/geosite.dat", ChecksumURL: server.URL + "/geosite.dat.sha256sum", UpdateInterval: "24h"},
		{Type: "geoip", URL: server.URL + "/geoip.dat", ChecksumURL: server.URL + "/geoip.dat.sha256sum", UpdateInterval: "24h"},
	})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := manager.Update(context.Background(), false)
	if err != nil || !updated {
		t.Fatalf("Update() = %v, %v", updated, err)
	}
	if data, err := os.ReadFile(filepath.Join(directory, "geosite.dat")); err != nil || string(data) != "site-data" {
		t.Fatalf("geosite.dat = %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(directory, "geoip.dat")); err != nil || string(data) != "ip-data" {
		t.Fatalf("geoip.dat = %q, %v", data, err)
	}
	if marker, err := os.ReadFile(filepath.Join(directory, "geosite.dat.sha256")); err != nil || len(marker) != 64 {
		t.Fatalf("checksum marker = %q, %v", marker, err)
	}
	requests := server.takeRequests()
	if len(requests) != 4 {
		t.Fatalf("requests = %v, want data and checksum for both files", requests)
	}
}

func TestGeoDataUpdateChecksumMismatchRetainsPair(t *testing.T) {
	server := newGeoTestServer(t)
	server.set("geosite.dat", []byte("old-site"), true)
	server.set("geoip.dat", []byte("old-ip"), true)
	directory := t.TempDir()
	manager, err := newGeoDataManager(directory, []ServerConfigGeoData{
		{Type: "geosite", URL: server.URL + "/geosite.dat", ChecksumURL: server.URL + "/geosite.dat.sha256sum", UpdateInterval: "0"},
		{Type: "geoip", URL: server.URL + "/geoip.dat", ChecksumURL: server.URL + "/geoip.dat.sha256sum", UpdateInterval: "0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	manager.client = server.Client()
	if _, err := manager.Update(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	beforeSite, _ := os.ReadFile(filepath.Join(directory, "geosite.dat"))
	beforeIP, _ := os.ReadFile(filepath.Join(directory, "geoip.dat"))
	server.mu.Lock()
	server.payload["geosite.dat"] = []byte("new-site")
	server.checksum["geosite.dat"] = strings.Repeat("0", 64)
	server.mu.Unlock()
	_, err = manager.Update(context.Background(), false)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum mismatch, got %v", err)
	}
	afterSite, _ := os.ReadFile(filepath.Join(directory, "geosite.dat"))
	afterIP, _ := os.ReadFile(filepath.Join(directory, "geoip.dat"))
	if string(afterSite) != string(beforeSite) || string(afterIP) != string(beforeIP) {
		t.Fatal("failed checksum replaced installed Geo data")
	}
}

func TestGeoDataOptionalChecksumAndSchedules(t *testing.T) {
	server := newGeoTestServer(t)
	server.set("geosite.dat", []byte("site-data"), false)
	server.set("geoip.dat", []byte("ip-data"), false)
	directory := t.TempDir()
	manager, err := newGeoDataManager(directory, []ServerConfigGeoData{
		{Type: "geosite", URL: server.URL + "/geosite.dat", UpdateInterval: "1h"},
		{Type: "geoip", URL: server.URL + "/geoip.dat", UpdateInterval: "0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	manager.client = server.Client()
	if _, err := manager.Update(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	for _, request := range server.takeRequests() {
		if strings.HasSuffix(request, ".sha256sum") {
			t.Fatalf("omitted ChecksumURL triggered a checksum request: %v", request)
		}
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(directory, "geosite.dat"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(directory, "geoip.dat"), old, old); err != nil {
		t.Fatal(err)
	}
	ipInfoBefore, _ := os.Stat(filepath.Join(directory, "geoip.dat"))
	updated, err := manager.Update(context.Background(), true)
	if err != nil || !updated {
		t.Fatalf("due update = %v, %v", updated, err)
	}
	requests := server.takeRequests()
	if len(requests) != 1 || !strings.HasSuffix(requests[0], "geosite.dat") {
		t.Fatalf("automatic update downloaded manual-only source: %v", requests)
	}
	ipInfoAfter, _ := os.Stat(filepath.Join(directory, "geoip.dat"))
	if !ipInfoBefore.ModTime().Equal(ipInfoAfter.ModTime()) {
		t.Fatal("automatic update replaced manual-only GeoIP file")
	}
	updated, err = manager.Update(context.Background(), true)
	if err != nil || updated {
		t.Fatalf("fresh update = %v, %v", updated, err)
	}
}

func TestGeoDataDefaultFamilyUsesBuiltInChecksums(t *testing.T) {
	server := newGeoTestServer(t)
	server.set("geosite.dat", []byte("site"), true)
	server.set("geoip.dat", []byte("ip"), true)
	directory := t.TempDir()
	manager, err := newGeoDataManager(directory, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Replace the built-in release base with the test server while keeping default checksum URLs.
	manager.sources["geosite"] = geoDataSource{kind: "geosite", url: server.URL + "/geosite.dat", checksumURL: server.URL + "/geosite.dat.sha256sum"}
	manager.sources["geoip"] = geoDataSource{kind: "geoip", url: server.URL + "/geoip.dat", checksumURL: server.URL + "/geoip.dat.sha256sum"}
	manager.client = server.Client()
	if updated, err := manager.Update(context.Background(), true); err != nil || updated {
		t.Fatalf("automatic default update = %v, %v", updated, err)
	}
	if updated, err := manager.Update(context.Background(), false); err != nil || !updated {
		t.Fatalf("manual default update = %v, %v", updated, err)
	}
	requests := server.takeRequests()
	if len(requests) != 4 {
		t.Fatalf("default update requests = %v", requests)
	}
}

func TestGeoDataRejectsOversizedChecksumResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/geosite.dat":
			_, _ = w.Write([]byte("data"))
		case "/geosite.dat.sha256sum":
			_, _ = w.Write([]byte(strings.Repeat("a", maxGeoChecksumSize+1)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	manager, err := newGeoDataManager(t.TempDir(), []ServerConfigGeoData{
		{Type: "geosite", URL: server.URL + "/geosite.dat", ChecksumURL: server.URL + "/geosite.dat.sha256sum", UpdateInterval: "0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	manager.client = server.Client()
	if _, err := manager.Update(context.Background(), false); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized checksum accepted: %v", err)
	}
}
