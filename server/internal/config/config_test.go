package config

import (
	"strings"
	"testing"
	"time"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	hash := strings.Repeat("a", 64)
	cfg, err := Load(envMap(map[string]string{
		"DIST_TOKENS": "mytoken=" + hash,
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ListenAddr != DefaultListenAddr {
		t.Errorf("ListenAddr = %q", cfg.ListenAddr)
	}
	if cfg.DataDir != DefaultDataDir {
		t.Errorf("DataDir = %q", cfg.DataDir)
	}
	if cfg.BaseURL != "" {
		t.Errorf("BaseURL = %q", cfg.BaseURL)
	}
	if cfg.MaxBodyBytes != DefaultMaxBodyBytes || cfg.MaxFileBytes != DefaultMaxFileBytes {
		t.Errorf("limits = %d/%d", cfg.MaxBodyBytes, cfg.MaxFileBytes)
	}
	if cfg.MaxAssets != 8 || cfg.MaxNotesBytes != DefaultMaxNotesBytes {
		t.Errorf("manifest limits = %d/%d", cfg.MaxAssets, cfg.MaxNotesBytes)
	}
	if cfg.UploadTimeout != DefaultUploadTimeout || cfg.WriteTimeout != DefaultWriteTimeout {
		t.Errorf("timeouts = %v/%v", cfg.UploadTimeout, cfg.WriteTimeout)
	}
	if cfg.Tokens["mytoken"] != hash {
		t.Errorf("token not parsed")
	}
	if cfg.ServeStatic {
		t.Error("ServeStatic should default to false")
	}
}

func TestLoadFull(t *testing.T) {
	hashA := strings.Repeat("a", 64)
	hashB := strings.ToUpper(strings.Repeat("b", 64))
	cfg, err := Load(envMap(map[string]string{
		"DIST_LISTEN_ADDR":    "127.0.0.1:18081",
		"DIST_DATA_DIR":       "/tmp/dist",
		"DIST_BASE_URL":       "https://download.example.com/",
		"DIST_TOKENS":         " mytoken=" + hashA + " , otherapp=" + hashB + " ",
		"DIST_PRODUCT_NAMES":  "mytoken=MyToken, otherapp=Other App",
		"DIST_MAX_BODY_BYTES": "2048",
		"DIST_MAX_FILE_BYTES": "1024",
		"DIST_UPLOAD_TIMEOUT": "30s",
		"DIST_SERVE_STATIC":   "true",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ListenAddr != "127.0.0.1:18081" || cfg.DataDir != "/tmp/dist" {
		t.Errorf("addr/dir = %q/%q", cfg.ListenAddr, cfg.DataDir)
	}
	if cfg.BaseURL != "https://download.example.com" {
		t.Errorf("BaseURL = %q", cfg.BaseURL)
	}
	if cfg.Tokens["otherapp"] != strings.ToLower(hashB) {
		t.Errorf("hash not lowercased: %q", cfg.Tokens["otherapp"])
	}
	if cfg.ProductNames["mytoken"] != "MyToken" || cfg.ProductNames["otherapp"] != "Other App" {
		t.Errorf("names = %v", cfg.ProductNames)
	}
	if cfg.MaxBodyBytes != 2048 || cfg.MaxFileBytes != 1024 || cfg.UploadTimeout != 30*time.Second || !cfg.ServeStatic {
		t.Errorf("overrides not applied: %+v", cfg)
	}
}

func TestLoadErrors(t *testing.T) {
	hash := strings.Repeat("a", 64)
	cases := map[string]map[string]string{
		"no tokens":            {},
		"bad hash":             {"DIST_TOKENS": "mytoken=abc"},
		"non hex hash":         {"DIST_TOKENS": "mytoken=" + strings.Repeat("z", 64)},
		"bad product":          {"DIST_TOKENS": "MyToken=" + hash},
		"duplicate product":    {"DIST_TOKENS": "mytoken=" + hash + ",mytoken=" + strings.Repeat("b", 64)},
		"duplicate hash":       {"DIST_TOKENS": "a=" + hash + ",b=" + hash},
		"missing equals":       {"DIST_TOKENS": "mytoken"},
		"bad base url":         {"DIST_TOKENS": "mytoken=" + hash, "DIST_BASE_URL": "ftp://x"},
		"unknown name product": {"DIST_TOKENS": "mytoken=" + hash, "DIST_PRODUCT_NAMES": "other=Other"},
		"empty name":           {"DIST_TOKENS": "mytoken=" + hash, "DIST_PRODUCT_NAMES": "mytoken="},
		"bad body bytes":       {"DIST_TOKENS": "mytoken=" + hash, "DIST_MAX_BODY_BYTES": "0"},
		"bad timeout":          {"DIST_TOKENS": "mytoken=" + hash, "DIST_UPLOAD_TIMEOUT": "soon"},
		"file > body":          {"DIST_TOKENS": "mytoken=" + hash, "DIST_MAX_BODY_BYTES": "100", "DIST_MAX_FILE_BYTES": "200"},
		"bad serve static":     {"DIST_TOKENS": "mytoken=" + hash, "DIST_SERVE_STATIC": "maybe"},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(envMap(env)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestErrorDoesNotEchoTokenLikeValue(t *testing.T) {
	secret := "super-secret-token-value"
	_, err := Load(envMap(map[string]string{
		"DIST_TOKENS": "mytoken=" + secret,
	}))
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked token-like value: %v", err)
	}
}
