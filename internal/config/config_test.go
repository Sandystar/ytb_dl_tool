package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeFNOSWebDAVPath(t *testing.T) {
	got, stripped := NormalizeFNOSWebDAVPath("/vol1/1000/Share/Media/Youtube/Updating")
	if !stripped || got != "/Share/Media/Youtube/Updating" {
		t.Fatalf("unexpected normalize result: got=%q stripped=%v", got, stripped)
	}
}

func TestSecretMaskPreservationAndTOMLRoundtrip(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "configs", "base.toml")
	mgr, err := NewManager(cfgPath)
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	initial := mgr.GetRawConfig()
	initial.WebDAV.Password = "RealSecretPass"
	initial.Git.Token = "pat_dummy_token_123"
	initial.Git.Password = "gitBasicSecret"
	masked, err := mgr.UpdateConfig(initial)
	if err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	if masked.WebDAV.Password != SecretMask || masked.Git.Token != SecretMask || masked.Git.Password != SecretMask {
		t.Fatalf("expected secrets to be masked, got %+v", masked)
	}

	// Updating another field while keeping masked placeholders must preserve real secrets on disk
	masked.Language = "en-US"
	if _, err := mgr.UpdateConfig(masked); err != nil {
		t.Fatalf("second UpdateConfig failed: %v", err)
	}

	reloaded, err := NewManager(cfgPath)
	if err != nil {
		t.Fatalf("reload NewManager failed: %v", err)
	}
	raw := reloaded.GetRawConfig()
	if raw.WebDAV.Password != "RealSecretPass" || raw.Git.Token != "pat_dummy_token_123" || raw.Git.Password != "gitBasicSecret" || raw.Language != "en-US" {
		t.Fatalf("secrets were not preserved across TOML reload: %+v", raw)
	}
}

func TestSeamlessLegacyBaseJSONMigration(t *testing.T) {
	tmp := t.TempDir()
	cfgDir := filepath.Join(tmp, "configs")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(cfgDir, "base.json")
	legacyJSON := `{"theme":"dark","work_dir":"D:/WorkRepo","git":{"auth_mode":"system","author_name":"Sandystar"}}`
	if err := os.WriteFile(legacyPath, []byte(legacyJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	tomlPath := filepath.Join(cfgDir, "base.toml")
	mgr, err := NewManager(tomlPath)
	if err != nil {
		t.Fatalf("migration failed: %v", err)
	}
	got := mgr.GetRawConfig()
	if got.Theme != "dark" || got.WorkDir != "D:/WorkRepo" || got.Git.AuthMode != "none" || got.Git.AuthorName != "Sandystar" {
		t.Fatalf("unexpected migrated config: %+v", got)
	}
	if _, err := os.Stat(tomlPath); err != nil {
		t.Fatalf("expected base.toml to exist: %v", err)
	}
	if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
		t.Fatalf("expected legacy base.json to be removed after migration")
	}
}
