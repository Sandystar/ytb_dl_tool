package workspace

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"ytb-dl-tool/internal/domain"
)

const (
	SourcesSchemaVersion    = 2
	SourceUpdatesFile       = "source-updates.toml"
	LegacySourceUpdatesJSON = "source-updates.json"
)

type rawSourceUpdatesTOML struct {
	SchemaVersion int               `toml:"schema_version"`
	Sources       map[string]string `toml:"sources"`
}

type rawSourcesFile struct {
	SchemaVersion int              `toml:"schema_version"`
	Sources       []rawSourceGroup `toml:"sources"`
}

type rawSourceGroup struct {
	Name    string            `toml:"name"`
	Targets []rawSourceTarget `toml:"targets"`
}

type rawSourceTarget struct {
	URL             string `toml:"url"`
	OutputDirectory string `toml:"output_directory"`
	Profile         string `toml:"profile"`
	Incremental     bool   `toml:"incremental"`
}

type rawKeywordFile struct {
	Groups   map[string]rawKeywordGroup  `toml:"groups"`
	Profiles map[string]rawFilterProfile `toml:"profiles"`
}

type rawKeywordGroup struct {
	Terms         []string `toml:"terms"`
	CaseSensitive bool     `toml:"case_sensitive"`
}

type rawFilterProfile struct {
	Extends            []string `toml:"extends"`
	DownloadConditions string   `toml:"download_conditions"`
	IncludeGroups      []string `toml:"include_groups"`
	ExcludeGroups      []string `toml:"exclude_groups"`
}

// MigrateLegacyWorkConfigs moves any legacy <workDir>/.config/* files into configsDir (./data/configs)
// and removes the legacy .config directory if empty.
func MigrateLegacyWorkConfigs(configsDir string, workDir string) {
	if strings.TrimSpace(configsDir) == "" || strings.TrimSpace(workDir) == "" {
		return
	}
	legacyDir := filepath.Join(workDir, ".config")
	st, err := os.Stat(legacyDir)
	if err != nil || !st.IsDir() {
		return
	}
	_ = os.MkdirAll(filepath.Join(configsDir, "keywords"), 0o755)

	moveIfDestMissing := func(rel string) {
		src := filepath.Join(legacyDir, rel)
		dst := filepath.Join(configsDir, rel)
		if sInfo, sErr := os.Stat(src); sErr == nil && !sInfo.IsDir() {
			if _, dErr := os.Stat(dst); errors.Is(dErr, os.ErrNotExist) {
				if data, rErr := os.ReadFile(src); rErr == nil {
					if wErr := writeFileAtomic(dst, data); wErr == nil {
						_ = os.Remove(src)
					}
				}
			}
		}
	}

	moveIfDestMissing("sources.toml")
	moveIfDestMissing("yt-dlp.conf")
	moveIfDestMissing(SourceUpdatesFile)
	moveIfDestMissing(LegacySourceUpdatesJSON)

	legacyKw := filepath.Join(legacyDir, "keywords")
	if entries, rErr := os.ReadDir(legacyKw); rErr == nil {
		for _, e := range entries {
			if !e.IsDir() {
				moveIfDestMissing(filepath.Join("keywords", e.Name()))
			}
		}
		if rem, _ := os.ReadDir(legacyKw); len(rem) == 0 {
			_ = os.Remove(legacyKw)
		}
	}
	if rem, _ := os.ReadDir(legacyDir); len(rem) == 0 {
		_ = os.Remove(legacyDir)
	}
}

// SourceUpdateKey computes the exact Python-compatible SHA-256 key: "source-<24hex>"
// over JSON array [name, url, posixOutputDir, filterProfile] without HTML escaping.
func SourceUpdateKey(name, rawURL, outputDir, profile string) string {
	posixDir := strings.Trim(filepath.ToSlash(outputDir), "/")
	arr := []string{name, rawURL, posixDir, profile}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(arr)
	// json.Encoder appends a trailing '\n'; strip it to match Python json.dumps(..., separators=(",", ":"))
	trimmed := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	sum := sha256.Sum256(trimmed)
	return "source-" + hex.EncodeToString(sum[:])[:24]
}

func LoadSourceUpdates(configsDir string) map[string]string {
	if strings.TrimSpace(configsDir) == "" {
		return map[string]string{}
	}
	tomlPath := filepath.Join(configsDir, SourceUpdatesFile)
	if raw, err := os.ReadFile(tomlPath); err == nil {
		content := string(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
		var doc rawSourceUpdatesTOML
		if _, dErr := toml.Decode(content, &doc); dErr == nil && doc.Sources != nil {
			return doc.Sources
		}
	}

	// Seamless one-time migration from legacy source-updates.json -> source-updates.toml
	legacyPath := filepath.Join(configsDir, LegacySourceUpdatesJSON)
	rawJSON, err := os.ReadFile(legacyPath)
	if err != nil {
		return map[string]string{}
	}
	var legacyDoc struct {
		SchemaVersion int               `json:"schemaVersion"`
		Sources       map[string]string `json:"sources"`
	}
	if err := json.Unmarshal(rawJSON, &legacyDoc); err != nil || legacyDoc.Sources == nil {
		return map[string]string{}
	}
	if sErr := SaveSourceUpdates(configsDir, legacyDoc.Sources); sErr == nil {
		_ = os.Remove(legacyPath)
	}
	return legacyDoc.Sources
}

func SaveSourceUpdates(configsDir string, updates map[string]string) error {
	p := filepath.Join(configsDir, SourceUpdatesFile)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("schema_version = 1\n\n[sources]\n")
	for _, k := range sortedKeys(updates) {
		b.WriteString(fmt.Sprintf("%s = %s\n", tomlQuote(k), tomlQuote(updates[k])))
	}
	return writeFileAtomic(p, []byte(b.String()))
}

func EnsureConfigsInitialized(configsDir string) error {
	if strings.TrimSpace(configsDir) == "" {
		return errors.New("未指定配置目录 (configsDir)")
	}
	kwDir := filepath.Join(configsDir, "keywords")
	if err := os.MkdirAll(kwDir, 0o755); err != nil {
		return err
	}
	sourcesPath := filepath.Join(configsDir, "sources.toml")
	if _, err := os.Stat(sourcesPath); errors.Is(err, os.ErrNotExist) {
		_ = writeFileAtomic(sourcesPath, []byte("schema_version = 2\n"))
	}
	groupsPath := filepath.Join(kwDir, "groups.toml")
	if _, err := os.Stat(groupsPath); errors.Is(err, os.ErrNotExist) {
		_ = writeFileAtomic(groupsPath, []byte(""))
	}
	profilesPath := filepath.Join(kwDir, "profiles.toml")
	if _, err := os.Stat(profilesPath); errors.Is(err, os.ErrNotExist) {
		_ = writeFileAtomic(profilesPath, []byte(""))
	}
	ytdlpConfPath := filepath.Join(configsDir, "yt-dlp.conf")
	if _, err := os.Stat(ytdlpConfPath); errors.Is(err, os.ErrNotExist) {
		_ = writeFileAtomic(ytdlpConfPath, []byte(DefaultYtDlpConfSample))
	}
	return nil
}

const DefaultYtDlpConfSample = `# ==============================================================================
# YTB Studio Deck — yt-dlp 下载行为样本配置 (yt-dlp.conf)
# 说明：代理(--proxy)、Cookie(--cookies)、Node运行时(--js-runtimes)、FFmpeg路径、
#       输出模板(-o)、归档记录(--download-archive)及关键词过滤均由程序动态注入，
#       请勿在此文件中重复硬编码上述动态参数。
# ==============================================================================

# 1. 音视频流选择与断点续传
-f bv+ba/b
--yes-playlist
--continue
--no-post-overwrites

# 2. 容器内嵌元数据（封面、标题作者日期、完整 info.json）
--embed-metadata
--embed-thumbnail
--embed-info-json

# 3. 独立附属文件落盘（供本地 index.csv 同步与 WebDAV 归档校验读取）
# --no-clean-info-json
--write-thumbnail
--write-description
--write-info-json
--no-write-playlist-metafiles

# 4. 统一输出封装格式（推荐 mkv 以完整支持全格式流合并与内嵌附件）
--merge-output-format mkv

# 5. YouTube 频道标签页抓取优化（跳过多余频道级鉴权探针）
--extractor-args youtubetab:skip=authcheck
`

func LoadRulesDocument(configsDir string, cookiePath string) (domain.WorkspaceRulesDocument, map[string]ResolvedPolicy, error) {
	if strings.TrimSpace(configsDir) == "" {
		return domain.WorkspaceRulesDocument{
			Sources:  []domain.SourceGroupDTO{},
			Groups:   []domain.KeywordGroupDTO{},
			Profiles: []domain.FilterProfileDTO{},
		}, map[string]ResolvedPolicy{}, errors.New("未指定配置目录 (configsDir)")
	}
	if err := EnsureConfigsInitialized(configsDir); err != nil {
		return domain.WorkspaceRulesDocument{}, nil, err
	}

	cfgDir := configsDir
	kwDir := filepath.Join(cfgDir, "keywords")

	groups, profiles, err := loadKeywordDirectory(kwDir)
	if err != nil {
		return domain.WorkspaceRulesDocument{}, nil, err
	}
	resolvedMap, err := ResolveAllProfiles(groups, profiles)
	if err != nil {
		return domain.WorkspaceRulesDocument{}, nil, err
	}

	sources, err := loadSourcesFile(filepath.Join(cfgDir, "sources.toml"), resolvedMap)
	if err != nil {
		return domain.WorkspaceRulesDocument{}, nil, err
	}

	ytDlpBytes, _ := os.ReadFile(filepath.Join(cfgDir, "yt-dlp.conf"))
	ytDlpText := strings.ReplaceAll(string(bytes.TrimPrefix(ytDlpBytes, []byte("\xef\xbb\xbf"))), "\r\n", "\n")

	refMap := make(map[string][]string)
	for _, p := range profiles {
		seen := make(map[string]struct{})
		for _, gid := range append(append([]string(nil), p.IncludeGroups...), p.ExcludeGroups...) {
			if _, ok := seen[gid]; !ok {
				seen[gid] = struct{}{}
				refMap[gid] = append(refMap[gid], p.ID)
			}
		}
	}

	groupDTOs := make([]domain.KeywordGroupDTO, 0, len(groups))
	for _, g := range groups {
		refs := refMap[g.ID]
		sort.Strings(refs)
		if refs == nil {
			refs = []string{}
		}
		groupDTOs = append(groupDTOs, domain.KeywordGroupDTO{
			ID:            g.ID,
			Terms:         g.Terms,
			CaseSensitive: g.CaseSensitive,
			ReferencedBy:  refs,
			File:          g.File,
		})
	}

	profileDTOs := make([]domain.FilterProfileDTO, 0, len(profiles))
	for _, p := range profiles {
		ext := p.Extends
		if ext == nil {
			ext = []string{}
		}
		inc := p.IncludeGroups
		if inc == nil {
			inc = []string{}
		}
		exc := p.ExcludeGroups
		if exc == nil {
			exc = []string{}
		}
		profileDTOs = append(profileDTOs, domain.FilterProfileDTO{
			ID:                 p.ID,
			Extends:            ext,
			DownloadConditions: p.DownloadConditions,
			IncludeGroups:      inc,
			ExcludeGroups:      exc,
			MatchFilter:        CompileMatchFilter(resolvedMap[p.ID]),
			File:               p.File,
		})
	}

	cookieExists := false
	if cookiePath != "" {
		if st, statErr := os.Stat(cookiePath); statErr == nil && !st.IsDir() {
			cookieExists = true
		}
	}

	return domain.WorkspaceRulesDocument{
		WorkConfigDir:  cfgDir,
		Sources:        sources,
		Groups:         groupDTOs,
		Profiles:       profileDTOs,
		YtDlpConf:      ytDlpText,
		CookieExists:   cookieExists,
		ResolvedCookie: cookiePath,
	}, resolvedMap, nil
}

func ValidateRulesPayload(payload domain.WorkspaceRulesPayload) (map[string]ResolvedPolicy, error) {
	groups := make([]KeywordGroup, 0, len(payload.Groups))
	for _, g := range payload.Groups {
		file := strings.TrimSpace(g.File)
		if file == "" {
			file = "groups.toml"
		}
		if filepath.Base(file) != file || !strings.HasSuffix(strings.ToLower(file), ".toml") {
			return nil, fmt.Errorf("无效关键词文件名：%s", file)
		}
		groups = append(groups, KeywordGroup{
			ID:            strings.TrimSpace(g.ID),
			Terms:         g.Terms,
			CaseSensitive: g.CaseSensitive,
			File:          file,
		})
	}

	profiles := make([]FilterProfile, 0, len(payload.Profiles))
	for _, p := range payload.Profiles {
		file := strings.TrimSpace(p.File)
		if file == "" {
			file = "profiles.toml"
		}
		if filepath.Base(file) != file || !strings.HasSuffix(strings.ToLower(file), ".toml") {
			return nil, fmt.Errorf("无效方案文件名：%s", file)
		}
		profiles = append(profiles, FilterProfile{
			ID:                 strings.TrimSpace(p.ID),
			Extends:            trimSlice(p.Extends),
			DownloadConditions: strings.TrimSpace(p.DownloadConditions),
			IncludeGroups:      trimSlice(p.IncludeGroups),
			ExcludeGroups:      trimSlice(p.ExcludeGroups),
			File:               file,
		})
	}

	resolvedMap, err := ResolveAllProfiles(groups, profiles)
	if err != nil {
		return nil, err
	}

	seenNames := make(map[string]struct{}, len(payload.Sources))
	for _, s := range payload.Sources {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			return nil, errors.New("下载源名称不能为空")
		}
		if _, dup := seenNames[name]; dup {
			return nil, fmt.Errorf("下载源名称重复：%s", name)
		}
		seenNames[name] = struct{}{}
		if len(s.Targets) == 0 {
			return nil, fmt.Errorf("下载源 %q 至少需要配置一条地址", name)
		}
		for _, t := range s.Targets {
			if err := validateSourceTarget(name, t.URL, t.OutputDirectory, t.Profile, resolvedMap); err != nil {
				return nil, err
			}
		}
	}

	if err := validateYtDlpConf(payload.YtDlpConf); err != nil {
		return nil, err
	}
	return resolvedMap, nil
}

func SaveRulesPayload(configsDir string, cookiePath string, payload domain.WorkspaceRulesPayload) (domain.WorkspaceRulesDocument, error) {
	if strings.TrimSpace(configsDir) == "" {
		return domain.WorkspaceRulesDocument{}, errors.New("未指定配置目录 (configsDir)")
	}
	if _, err := ValidateRulesPayload(payload); err != nil {
		return domain.WorkspaceRulesDocument{}, err
	}
	if err := EnsureConfigsInitialized(configsDir); err != nil {
		return domain.WorkspaceRulesDocument{}, err
	}

	cfgDir := configsDir
	kwDir := filepath.Join(cfgDir, "keywords")

	kwFiles, err := serializeKeywordFiles(payload.Groups, payload.Profiles)
	if err != nil {
		return domain.WorkspaceRulesDocument{}, err
	}
	sourcesContent := serializeSources(payload.Sources)
	ytdlpContent := strings.ReplaceAll(strings.TrimRight(payload.YtDlpConf, "\r\n"), "\r\n", "\n") + "\n"

	// Remove stale keyword .toml files not in kwFiles, then write updated ones atomically
	existingEntries, _ := os.ReadDir(kwDir)
	for _, name := range sortedKeys(kwFiles) {
		if err := writeFileAtomic(filepath.Join(kwDir, name), []byte(kwFiles[name])); err != nil {
			return domain.WorkspaceRulesDocument{}, err
		}
	}
	for _, e := range existingEntries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".toml") {
			if _, keep := kwFiles[e.Name()]; !keep {
				_ = os.Remove(filepath.Join(kwDir, e.Name()))
			}
		}
	}

	if err := writeFileAtomic(filepath.Join(cfgDir, "sources.toml"), []byte(sourcesContent)); err != nil {
		return domain.WorkspaceRulesDocument{}, err
	}
	if err := writeFileAtomic(filepath.Join(cfgDir, "yt-dlp.conf"), []byte(ytdlpContent)); err != nil {
		return domain.WorkspaceRulesDocument{}, err
	}

	doc, _, err := LoadRulesDocument(configsDir, cookiePath)
	return doc, err
}

func loadKeywordDirectory(kwDir string) ([]KeywordGroup, []FilterProfile, error) {
	entries, err := os.ReadDir(kwDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".toml") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	var groups []KeywordGroup
	var profiles []FilterProfile

	for _, name := range names {
		full := filepath.Join(kwDir, name)
		rawBytes, err := os.ReadFile(full)
		if err != nil {
			return nil, nil, err
		}
		content := string(bytes.TrimPrefix(rawBytes, []byte("\xef\xbb\xbf")))
		if strings.TrimSpace(content) == "" {
			continue
		}
		var parsed rawKeywordFile
		if _, err := toml.Decode(content, &parsed); err != nil {
			return nil, nil, fmt.Errorf("解析 %s 失败：%w", name, err)
		}
		for _, gid := range sortedKeys(parsed.Groups) {
			rg := parsed.Groups[gid]
			groups = append(groups, KeywordGroup{
				ID:            gid,
				Terms:         rg.Terms,
				CaseSensitive: rg.CaseSensitive,
				File:          name,
			})
		}
		for _, pid := range sortedKeys(parsed.Profiles) {
			rp := parsed.Profiles[pid]
			profiles = append(profiles, FilterProfile{
				ID:                 pid,
				Extends:            rp.Extends,
				DownloadConditions: rp.DownloadConditions,
				IncludeGroups:      rp.IncludeGroups,
				ExcludeGroups:      rp.ExcludeGroups,
				File:               name,
			})
		}
	}
	return groups, profiles, nil
}

func loadSourcesFile(path string, resolvedProfiles map[string]ResolvedPolicy) ([]domain.SourceGroupDTO, error) {
	rawBytes, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []domain.SourceGroupDTO{}, nil
		}
		return nil, err
	}
	content := string(bytes.TrimPrefix(rawBytes, []byte("\xef\xbb\xbf")))
	if strings.TrimSpace(content) == "" {
		return []domain.SourceGroupDTO{}, nil
	}
	var parsed rawSourcesFile
	if _, err := toml.Decode(content, &parsed); err != nil {
		return nil, fmt.Errorf("解析 sources.toml 失败：%w", err)
	}
	if parsed.SchemaVersion != 0 && parsed.SchemaVersion != SourcesSchemaVersion {
		return nil, fmt.Errorf("sources.toml schema_version 不受支持：%d", parsed.SchemaVersion)
	}

	out := make([]domain.SourceGroupDTO, 0, len(parsed.Sources))
	seenNames := make(map[string]struct{}, len(parsed.Sources))
	for i, sg := range parsed.Sources {
		name := strings.TrimSpace(sg.Name)
		if name == "" {
			return nil, fmt.Errorf("sources.toml 第 %d 组缺少名称", i+1)
		}
		if _, dup := seenNames[name]; dup {
			return nil, fmt.Errorf("sources.toml 存在重复来源名称：%s", name)
		}
		seenNames[name] = struct{}{}
		if len(sg.Targets) == 0 {
			return nil, fmt.Errorf("来源 %q 没有配置 targets", name)
		}
		targets := make([]domain.SourceTargetDTO, 0, len(sg.Targets))
		for j, t := range sg.Targets {
			cleanDir := strings.Trim(strings.ReplaceAll(strings.TrimSpace(t.OutputDirectory), "\\", "/"), "/")
			prof := strings.TrimSpace(t.Profile)
			rawURL := strings.TrimSpace(t.URL)
			if err := validateSourceTarget(name, rawURL, cleanDir, prof, resolvedProfiles); err != nil {
				return nil, err
			}
			targets = append(targets, domain.SourceTargetDTO{
				ID:              fmt.Sprintf("source-%03d-%02d", i+1, j+1),
				URL:             rawURL,
				OutputDirectory: cleanDir,
				Profile:         prof,
				Incremental:     t.Incremental,
			})
		}
		out = append(out, domain.SourceGroupDTO{
			ID:      fmt.Sprintf("source-%03d", i+1),
			Name:    name,
			Targets: targets,
		})
	}
	return out, nil
}

func validateSourceTarget(sourceName, rawURL, outputDir, profile string, resolvedProfiles map[string]ResolvedPolicy) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("来源 %q 包含无效 HTTP(S) URL：%s", sourceName, rawURL)
	}
	cleanDir := strings.TrimSpace(strings.ReplaceAll(outputDir, "\\", "/"))
	if cleanDir == "" || strings.HasPrefix(cleanDir, "/") || strings.Contains(cleanDir, "..") {
		return fmt.Errorf("来源 %q 的输出目录必须是安全的相对路径：%s", sourceName, outputDir)
	}
	if p := strings.TrimSpace(profile); p != "" {
		if _, ok := resolvedProfiles[p]; !ok {
			return fmt.Errorf("来源 %q 引用了不存在的过滤方案：%s", sourceName, p)
		}
	}
	return nil
}

func validateYtDlpConf(text string) error {
	forbidden := []string{"-o ", "--output", "--download-archive", "--match-filter", "--cookies"}
	for idx, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		for _, f := range forbidden {
			if line == strings.TrimSpace(f) || strings.HasPrefix(line, strings.TrimSpace(f)+" ") || strings.HasPrefix(line, strings.TrimSpace(f)+"=") {
				return fmt.Errorf("yt-dlp.conf 第 %d 行包含由程序动态托管的参数 %q，请移除该行", idx+1, strings.TrimSpace(f))
			}
		}
	}
	return nil
}

func serializeSources(sources []domain.SourceGroupDTO) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("schema_version = %d\n", SourcesSchemaVersion))
	for _, sg := range sources {
		b.WriteString("\n[[sources]]\n")
		b.WriteString(fmt.Sprintf("name = %s\n", tomlQuote(strings.TrimSpace(sg.Name))))
		for _, t := range sg.Targets {
			cleanDir := strings.Trim(strings.ReplaceAll(strings.TrimSpace(t.OutputDirectory), "\\", "/"), "/")
			b.WriteString("\n[[sources.targets]]\n")
			b.WriteString(fmt.Sprintf("url = %s\n", tomlQuote(strings.TrimSpace(t.URL))))
			b.WriteString(fmt.Sprintf("output_directory = %s\n", tomlQuote(cleanDir)))
			b.WriteString(fmt.Sprintf("profile = %s\n", tomlQuote(strings.TrimSpace(t.Profile))))
			b.WriteString(fmt.Sprintf("incremental = %v\n", t.Incremental))
		}
	}
	return b.String()
}

func serializeKeywordFiles(groups []domain.KeywordGroupDTO, profiles []domain.FilterProfileDTO) (map[string]string, error) {
	files := map[string]*strings.Builder{}
	ensureBuilder := func(name string) *strings.Builder {
		if b, ok := files[name]; ok {
			return b
		}
		b := &strings.Builder{}
		files[name] = b
		return b
	}

	sortedGroups := append([]domain.KeywordGroupDTO(nil), groups...)
	sort.Slice(sortedGroups, func(i, j int) bool { return sortedGroups[i].ID < sortedGroups[j].ID })
	for _, g := range sortedGroups {
		fname := strings.TrimSpace(g.File)
		if fname == "" {
			fname = "groups.toml"
		}
		deduped, err := DeduplicateTerms(g.Terms, g.CaseSensitive)
		if err != nil {
			return nil, err
		}
		b := ensureBuilder(fname)
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(fmt.Sprintf("[groups.%s]\n", strings.TrimSpace(g.ID)))
		b.WriteString(fmt.Sprintf("terms = [%s]\n", formatStringArray(deduped)))
		if g.CaseSensitive {
			b.WriteString("case_sensitive = true\n")
		}
	}

	sortedProfiles := append([]domain.FilterProfileDTO(nil), profiles...)
	sort.Slice(sortedProfiles, func(i, j int) bool { return sortedProfiles[i].ID < sortedProfiles[j].ID })
	for _, p := range sortedProfiles {
		fname := strings.TrimSpace(p.File)
		if fname == "" {
			fname = "profiles.toml"
		}
		b := ensureBuilder(fname)
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(fmt.Sprintf("[profiles.%s]\n", strings.TrimSpace(p.ID)))
		if ext := trimSlice(p.Extends); len(ext) > 0 {
			b.WriteString(fmt.Sprintf("extends = [%s]\n", formatStringArray(ext)))
		}
		if cond := strings.TrimSpace(p.DownloadConditions); cond != "" {
			b.WriteString(fmt.Sprintf("download_conditions = %s\n", tomlQuote(cond)))
		}
		if inc := trimSlice(p.IncludeGroups); len(inc) > 0 {
			b.WriteString(fmt.Sprintf("include_groups = [%s]\n", formatStringArray(inc)))
		}
		if exc := trimSlice(p.ExcludeGroups); len(exc) > 0 {
			b.WriteString(fmt.Sprintf("exclude_groups = [%s]\n", formatStringArray(exc)))
		}
	}

	if len(files) == 0 {
		files["groups.toml"] = &strings.Builder{}
		files["profiles.toml"] = &strings.Builder{}
	}

	res := make(map[string]string, len(files))
	for k, b := range files {
		res[k] = b.String()
	}
	return res, nil
}

func formatStringArray(items []string) string {
	quoted := make([]string, 0, len(items))
	for _, item := range items {
		quoted = append(quoted, tomlQuote(item))
	}
	return strings.Join(quoted, ", ")
}

func tomlQuote(s string) string {
	var buf bytes.Buffer
	_ = toml.NewEncoder(&buf).Encode(map[string]string{"v": s})
	line := strings.TrimSpace(buf.String())
	return strings.TrimPrefix(line, "v = ")
}

func trimSlice(in []string) []string {
	var out []string
	seen := make(map[string]struct{}, len(in))
	for _, v := range in {
		t := strings.TrimSpace(v)
		if t == "" {
			continue
		}
		if _, dup := seen[t]; !dup {
			seen[t] = struct{}{}
			out = append(out, t)
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func writeFileAtomic(target string, data []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, target)
}
