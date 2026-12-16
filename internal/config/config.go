package config

import (
	"os"
	"strconv"
	"strings"
)

// Config holds runtime configuration for the download center server.
type Config struct {
	ListenAddr       string
	Domain           string
	DataDir          string
	FilesDir         string
	AdminUser        string
	AdminPass        string
	MaxUploadBytes   int64
	MaxTrafficLogs   int
	TrustedProxies   []string
	SiteTitle        string
}

func Load() *Config {
	dataDir := envOr("DC_DATA_DIR", "./data")
	filesDir := envOr("DC_FILES_DIR", "./files")
	maxUploadMB := envInt64Or("DC_MAX_UPLOAD_MB", 4096) // 4 GB default
	maxLogs := envIntOr("DC_MAX_TRAFFIC_LOGS", 50000)

	proxiesRaw := envOr("DC_TRUSTED_PROXIES", "127.0.0.1,::1")
	var proxies []string
	for _, p := range strings.Split(proxiesRaw, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			proxies = append(proxies, p)
		}
	}

	return &Config{
		ListenAddr:     envOr("DC_LISTEN_ADDR", "127.0.0.1:8080"),
		Domain:         strings.TrimRight(envOr("DC_DOMAIN", "gsmhai.bbroot.com"), "/"),
		DataDir:        dataDir,
		FilesDir:       filesDir,
		AdminUser:      envOr("DC_ADMIN_USER", "admin"),
		AdminPass:      envOr("DC_ADMIN_PASS", ""),
		MaxUploadBytes: maxUploadMB * 1024 * 1024,
		MaxTrafficLogs: maxLogs,
		TrustedProxies: proxies,
		SiteTitle:      envOr("DC_SITE_TITLE", "软件下载中心"),
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envIntOr(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

func envInt64Or(key string, fallback int64) int64 {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}
