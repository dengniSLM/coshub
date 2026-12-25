package config

import (
	"os"
	"strconv"
	"strings"
)

// DefaultVersion 为应用默认语义版本号（可通过编译期 -ldflags -X 或环境变量 APP_VERSION 覆盖）
var DefaultVersion = "0.2.0"

// Config 保存服务运行期全部配置参数
type Config struct {
	Env          string
	Port         int
	MediaRoot    string
	CacheRoot    string
	WebDistDir   string
	DatabaseURL  string
	ThumbWorkers            int
	VAAPIDevice             string
	Version                 string
	DefaultArchivePasswords []string
}

// Load 从环境变量加载配置并提供安全的默认值
func Load() Config {
	return Config{
		Env:          getEnv("ENV", "production"),
		Port:         getEnvInt("PORT", 38095),
		MediaRoot:    getEnv("MEDIA_ROOT", "/data/cosplay"),
		CacheRoot:    getEnv("CACHE_ROOT", "/app/cache"),
		WebDistDir:   getEnv("WEB_DIST_DIR", "/app/web/dist"),
		DatabaseURL:  getEnv("DATABASE_URL", ""),
		ThumbWorkers:            getEnvInt("THUMB_WORKERS", 4),
		VAAPIDevice:             getEnv("VAAPI_DEVICE", "/dev/dri/renderD128"),
		Version:                 getEnv("APP_VERSION", DefaultVersion),
		DefaultArchivePasswords: parsePasswordList(os.Getenv("DEFAULT_ARCHIVE_PASSWORDS")),
	}
}

func parsePasswordList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r'
	})
	seen := make(map[string]struct{}, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; !exists {
			seen[trimmed] = struct{}{}
			out = append(out, trimmed)
		}
	}
	return out
}

func getEnv(key, fallback string) string {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	val, ok := os.LookupEnv(key)
	if !ok || val == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(val)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}
