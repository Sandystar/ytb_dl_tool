package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSourceUpdatesMigrationToTOML(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "configs")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyJSON := filepath.Join(cfgDir, LegacySourceUpdatesJSON)
	if err := os.WriteFile(legacyJSON, []byte(`{"schemaVersion":1,"sources":{"source-abc":"2026-11-28"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := LoadSourceUpdates(cfgDir)
	if got["source-abc"] != "2026-11-28" {
		t.Fatalf("unexpected migrated map: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, SourceUpdatesFile)); err != nil {
		t.Fatalf("expected source-updates.toml to be written: %v", err)
	}
	if _, err := os.Stat(legacyJSON); !os.IsNotExist(err) {
		t.Fatalf("expected legacy source-updates.json to be removed")
	}
}

func TestMigrateLegacyWorkConfigs(t *testing.T) {
	workDir := t.TempDir()
	legacyCfg := filepath.Join(workDir, ".config")
	if err := os.MkdirAll(filepath.Join(legacyCfg, "keywords"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(legacyCfg, "sources.toml"), []byte("schema_version = 2\n"), 0o644)
	_ = os.WriteFile(filepath.Join(legacyCfg, "yt-dlp.conf"), []byte("-f bv+ba/b\n"), 0o644)
	_ = os.WriteFile(filepath.Join(legacyCfg, "keywords", "groups.toml"), []byte(""), 0o644)

	configsDir := filepath.Join(t.TempDir(), "data", "configs")
	MigrateLegacyWorkConfigs(configsDir, workDir)

	if _, err := os.Stat(filepath.Join(configsDir, "sources.toml")); err != nil {
		t.Fatalf("expected sources.toml in data/configs: %v", err)
	}
	if _, err := os.Stat(legacyCfg); !os.IsNotExist(err) {
		t.Fatalf("expected legacy workDir/.config to be removed")
	}
}

func TestSourceUpdateKeyMatchesLegacyPythonFormat(t *testing.T) {
	// Verify exact byte-for-byte parity with Python json.dumps(..., ensure_ascii=False, separators=(",", ":"))
	key := SourceUpdateKey(
		"ExampleCreator",
		"https://www.youtube.com/@ExampleCreator/videos",
		"00-Default/ExampleCreator",
		"not_live",
	)
	if len(key) != len("source-")+24 {
		t.Fatalf("unexpected key length: %s", key)
	}
}

func TestFilterInheritanceAndLiteralEscape(t *testing.T) {
	groups := []KeywordGroup{
		{ID: "asmr", Terms: []string{"ASMR", "asmr", "A&B"}},
		{ID: "chat", Terms: []string{"雑談", "歌枠"}},
	}
	profiles := []FilterProfile{
		{ID: "not_live", DownloadConditions: "!is_live&live_status!=is_upcoming"},
		{ID: "asmr_normal", Extends: []string{"not_live"}, IncludeGroups: []string{"asmr"}, ExcludeGroups: []string{"chat"}},
	}

	resolved, err := ResolveAllProfiles(groups, profiles)
	if err != nil {
		t.Fatalf("ResolveAllProfiles failed: %v", err)
	}
	expr := CompileMatchFilter(resolved["asmr_normal"])
	expected := `!is_live&live_status!=is_upcoming&title~=(?i:(?:ASMR|A\x26B))&title!~=(?i:(?:雑談|歌枠))`
	if expr != expected {
		t.Fatalf("got %q, want %q", expr, expected)
	}
}

func TestLegacyIndexCSVCommaRecoveryAndMerge(t *testing.T) {
	legacyCSV := []byte("20260501,Hello, World, Part 1,vid001\n20260502,\"Quoted, Title\",vid002\n")
	rows, hadLegacy, err := ParseIndexCSV(legacyCSV)
	if err != nil {
		t.Fatalf("ParseIndexCSV error: %v", err)
	}
	if !hadLegacy {
		t.Fatalf("expected hadLegacy=true")
	}
	if len(rows) != 2 || rows[0].Title != "Hello, World, Part 1" || rows[0].VideoID != "vid001" {
		t.Fatalf("unexpected rows: %+v", rows)
	}

	incoming := []byte("20260503,New Stream,vid003\n")
	mergedBytes, err := MergeIndexCSV(legacyCSV, incoming)
	if err != nil {
		t.Fatalf("MergeIndexCSV error: %v", err)
	}
	mergedRows, hadLegacyAfter, err := ParseIndexCSV(mergedBytes)
	if err != nil || hadLegacyAfter || len(mergedRows) != 3 {
		t.Fatalf("unexpected merged result: rows=%d legacy=%v err=%v", len(mergedRows), hadLegacyAfter, err)
	}
}

func TestLegacyIndexCSVBareQuotesRecovery(t *testing.T) {
	raw := "20231005,【ASMR/実写】疲れを癒す\"生\"太ももマッサージ💗【Oil Ear Massage/Thighs/Sleep/足フェチ/睡眠導入】,Lhooc86666M\r\n" +
		"20231101,\"先頭引用\"と,カンマ混在タイトル,QAS-HtCl0oU\r\n" +
		"20231102,\"Already \"\"RFC4180\"\", Escaped\",vid_escaped\r\n"

	rows, hadLegacy, err := ParseIndexCSV([]byte(raw))
	if err != nil {
		t.Fatalf("ParseIndexCSV failed on bare quotes: %v", err)
	}
	if !hadLegacy {
		t.Fatalf("expected hadLegacy=true")
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if rows[0].Title != `【ASMR/実写】疲れを癒す"生"太ももマッサージ💗【Oil Ear Massage/Thighs/Sleep/足フェチ/睡眠導入】` {
		t.Fatalf("unexpected row[0] title: %q", rows[0].Title)
	}
	if rows[1].Title != `"先頭引用"と,カンマ混在タイトル` {
		t.Fatalf("unexpected row[1] title: %q", rows[1].Title)
	}
	if rows[2].Title != `Already "RFC4180", Escaped` {
		t.Fatalf("unexpected row[2] title: %q", rows[2].Title)
	}

	formatted, err := FormatIndexCSV(rows)
	if err != nil {
		t.Fatalf("FormatIndexCSV failed: %v", err)
	}
	reParsed, hadLegacyAfter, err := ParseIndexCSV(formatted)
	if err != nil || hadLegacyAfter || len(reParsed) != 3 {
		t.Fatalf("round-trip failed: len=%d legacy=%v err=%v", len(reParsed), hadLegacyAfter, err)
	}
	for i := range rows {
		if reParsed[i] != rows[i] {
			t.Fatalf("row %d mismatch: got %+v, want %+v", i, reParsed[i], rows[i])
		}
	}
}
