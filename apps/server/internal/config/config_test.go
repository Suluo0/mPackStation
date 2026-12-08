package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadEffectiveConfigPrecedence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	content := "listen_addr = \"0.0.0.0:18872\"\ndata_dir = \"old # folder\" # keep the hash\ndownload_concurrency = 2\nhttp_read_header_timeout = \"9s\"\ntask_recover_interval = \"12s\"\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MPACK_DOWNLOAD_CONCURRENCY", "8")
	t.Setenv("MPACK_HTTP_READ_TIMEOUT", "39s")
	t.Setenv("MPACK_DATA", "old-env")
	t.Setenv("MPACK_DATA_DIR", "canonical-env")
	addr := ListenAddr
	data := t.TempDir()
	config, err := Load(path, Overrides{ListenAddr: &addr, DataDir: &data})
	if err != nil {
		t.Fatal(err)
	}
	if config.ListenAddr != ListenAddr || config.FrontendOrigin != FrontendOrigin || config.DataDir != data ||
		config.DownloadConcurrency != 8 || config.HTTPReadHeaderTimeout != 9*time.Second ||
		config.HTTPReadTimeout != 39*time.Second || config.TaskRecoverInterval != 12*time.Second {
		t.Fatalf("unexpected effective config: %+v", config)
	}
	config, err = Load(path, Overrides{ListenAddr: &addr})
	if err != nil || filepath.Base(config.DataDir) != "canonical-env" {
		t.Fatalf("canonical environment alias did not win: config=%+v err=%v", config, err)
	}
}

func TestLoadRejectsInvalidEffectiveConfig(t *testing.T) {
	for _, test := range []struct{ key, value string }{
		{"listen_addr", "0.0.0.0:18872"},
		{"listen_addr", "127.0.0.1:18871"},
		{"listen_addr", "127.0.0.1:0"},
		{"frontend_origin", "http://127.0.0.1:5273"},
		{"allow_lan", "true"},
		{"allow_lan", "misconfigured"},
		{"download_concurrency", "six"},
		{"download_concurrency", "17"},
		{"readonly_side_effect_qps", "0"},
		{"task_recover_interval", "invalid"},
		{"http_read_header_timeout", "-1s"},
		{"http_read_timeout", "0s"},
		{"http_write_timeout", "-1s"},
		{"log_level", "verbose"},
		{"log_max_bytes", "-1"},
		{"data_dir", ""},
	} {
		t.Run(test.key+"="+test.value, func(t *testing.T) {
			t.Setenv("MPACK_"+strings.ToUpper(test.key), test.value)
			if _, err := Load("", Overrides{}); err == nil || !strings.Contains(err.Error(), test.key) {
				t.Fatalf("Load invalid %s: %v", test.key, err)
			}
		})
	}
	addr := "0.0.0.0:18872"
	if _, err := Load("", Overrides{ListenAddr: &addr}); err == nil || !strings.Contains(err.Error(), "listen_addr") {
		t.Fatalf("final CLI address was not rejected: %v", err)
	}
}

func TestLoadAllowsMissingDefaultButRejectsMissingExplicitFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.toml")
	config, err := Load(path, Overrides{})
	if err != nil || config.ListenAddr != ListenAddr || config.FrontendOrigin != FrontendOrigin || !filepath.IsAbs(config.DataDir) {
		t.Fatalf("local defaults: %+v %v", config, err)
	}
	if _, err := Load(path, Overrides{RequireFile: true}); !os.IsNotExist(err) {
		t.Fatalf("explicit file missing: %v", err)
	}
}

func TestDataDirectoryPreflight(t *testing.T) {
	root := t.TempDir()
	if err := VerifyDataDirectory(filepath.Join(root, "missing")); err != nil {
		t.Fatal(err)
	}
	if err := VerifyDataDirectory(root); err != nil {
		t.Fatal(err)
	}
	wal := filepath.Join(root, "mpackstation.db-wal")
	if err := os.WriteFile(wal, []byte("preserve existing data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyDataDirectory(root); err == nil || !strings.Contains(err.Error(), "nonempty") {
		t.Fatalf("missing main DB with a WAL was not rejected: %v", err)
	}
	if b, err := os.ReadFile(wal); err != nil || string(b) != "preserve existing data" {
		t.Fatalf("preflight changed existing bytes: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "mpackstation.db"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyDataDirectory(root); err != nil {
		t.Fatal(err)
	}
}
