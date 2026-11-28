package archiver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"ytb-dl-tool/internal/config"
	"ytb-dl-tool/internal/domain"
	"ytb-dl-tool/internal/webdav"
	"ytb-dl-tool/internal/workspace"
)

var (
	yearFolderRe    = regexp.MustCompile(`^20\d{2}$`)
	partialStreamRe = regexp.MustCompile(`\.f\d+\.[a-z0-9]+(\.(part|ytdl|temp|tmp))?$`)
	sidecarSuffixes = []string{
		".info.json",
		".live_chat.json",
		".description",
		".webp",
		".jpg",
		".jpeg",
		".png",
	}
)

var requiredGitIgnoreLines = []string{
	"cookies.txt",
	"yt-dlp/",
	"yt-dlp.exe",
	"ffmpeg/",
	"*.mkv",
	"*.mp4",
	"*.webm",
	"*.flv",
	"*.avi",
	"*.mov",
	"*.m4a",
	"*.mp3",
	"*.opus",
	"*.part",
	"*.part-*",
	"*.ytdl",
	"*.temp",
	"*.tmp",
	"*.ytb-pending",
	".ytb-archive-journal/",
	"*.legacy.bak",
}

// EnsureWorkGitIgnore guarantees workDir/.gitignore blocks raw media and partial artifacts.
func EnsureWorkGitIgnore(workDir string) (bool, error) {
	if strings.TrimSpace(workDir) == "" {
		return false, nil
	}
	giPath := filepath.Join(workDir, ".gitignore")
	raw, err := os.ReadFile(giPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	existingText := strings.ReplaceAll(string(raw), "\r\n", "\n")
	existingSet := make(map[string]struct{})
	for _, l := range strings.Split(existingText, "\n") {
		t := strings.TrimSpace(l)
		if t != "" && !strings.HasPrefix(t, "#") {
			existingSet[t] = struct{}{}
		}
	}
	var missing []string
	for _, req := range requiredGitIgnoreLines {
		if _, ok := existingSet[req]; !ok {
			missing = append(missing, req)
		}
	}
	if len(missing) == 0 {
		return false, nil
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(existingText, "\n"))
	if b.Len() > 0 {
		b.WriteString("\n\n")
	}
	b.WriteString("# Managed media & partial noise exclusions\n")
	for _, m := range missing {
		b.WriteString(m + "\n")
	}
	if err := os.WriteFile(giPath, []byte(b.String()), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// ScanHygiene inspects local outputRoot (and optionally remote WebDAV author directories)
// for the 5 agreed noise categories while strictly protecting archived videos' 0-byte descriptions.
func ScanHygiene(ctx context.Context, cfgMgr *config.Manager, includeRemote bool) (domain.HygieneReport, error) {
	workDir := cfgMgr.ResolveWorkDir()
	outputRoot := cfgMgr.ResolveOutputRoot()
	rawCfg := cfgMgr.GetRawConfig()
	archiveName := rawCfg.Download.ArchiveFilename

	giSynced, _ := EnsureWorkGitIgnore(workDir)

	var items []domain.NoiseItem
	seq := 0
	nextID := func() string {
		seq++
		return fmt.Sprintf("noise-%04d", seq)
	}

	if outputRoot != "" {
		if cats, err := os.ReadDir(outputRoot); err == nil {
			for _, cat := range cats {
				if !cat.IsDir() || strings.HasPrefix(cat.Name(), ".") {
					continue
				}
				catDir := filepath.Join(outputRoot, cat.Name())
				authors, _ := os.ReadDir(catDir)
				for _, author := range authors {
					if !author.IsDir() || strings.HasPrefix(author.Name(), ".") {
						continue
					}
					authorDir := filepath.Join(catDir, author.Name())
					authorRel := filepath.ToSlash(filepath.Join(cat.Name(), author.Name()))

					archivedIDs := map[string]struct{}{}
					if archBytes, aErr := os.ReadFile(filepath.Join(authorDir, archiveName)); aErr == nil {
						archivedIDs = workspace.ExtractArchivedVideoIDs(archBytes)
					}

					subEntries, _ := os.ReadDir(authorDir)
					for _, sub := range subEntries {
						subPath := filepath.Join(authorDir, sub.Name())
						subRel := authorRel + "/" + sub.Name()

						// Category 3: Legacy NA/ directory
						if sub.IsDir() && sub.Name() == "NA" {
							sz := calcDirSize(subPath)
							items = append(items, domain.NoiseItem{
								ID:       nextID(),
								Category: "na_dir",
								Location: "local",
								Path:     subPath,
								RelPath:  subRel,
								IsDir:    true,
								Size:     sz,
								Reason:   "旧版播放列表/频道级无日期残留目录 (NA/)",
							})
							continue
						}

						// Local hidden archive journal or pending files inside author dir
						if sub.IsDir() && sub.Name() == ".ytb-archive-journal" {
							items = append(items, domain.NoiseItem{
								ID:       nextID(),
								Category: "partial",
								Location: "local",
								Path:     subPath,
								RelPath:  subRel,
								IsDir:    true,
								Size:     calcDirSize(subPath),
								Reason:   "旧版归档状态日志残留目录",
							})
							continue
						}

						if !sub.IsDir() {
							if isPartialNoiseFile(sub.Name()) {
								info, _ := sub.Info()
								var sz int64
								if info != nil {
									sz = info.Size()
								}
								items = append(items, domain.NoiseItem{
									ID:       nextID(),
									Category: "partial",
									Location: "local",
									Path:     subPath,
									RelPath:  subRel,
									Size:     sz,
									Reason:   "临时或备份残留文件",
								})
							}
							continue
						}

						if !yearFolderRe.MatchString(sub.Name()) {
							continue
						}

						// Walk Date directories inside Year folder
						dateDirs, _ := os.ReadDir(subPath)
						if len(dateDirs) == 0 {
							items = append(items, domain.NoiseItem{
								ID:       nextID(),
								Category: "empty_dir",
								Location: "local",
								Path:     subPath,
								RelPath:  subRel,
								IsDir:    true,
								Reason:   "空年份目录",
							})
							continue
						}

						for _, dEntry := range dateDirs {
							if !dEntry.IsDir() {
								continue
							}
							dPath := filepath.Join(subPath, dEntry.Name())
							dRel := subRel + "/" + dEntry.Name()
							files, _ := os.ReadDir(dPath)
							if len(files) == 0 {
								items = append(items, domain.NoiseItem{
									ID:       nextID(),
									Category: "empty_dir",
									Location: "local",
									Path:     dPath,
									RelPath:  dRel,
									IsDir:    true,
									Reason:   "空日期目录",
								})
								continue
							}

							// Discover complete media IDs present in this date folder
							localVideoIDs := make(map[string]struct{})
							for _, f := range files {
								if !f.IsDir() && isCompleteMediaFilename(f.Name()) {
									ext := filepath.Ext(f.Name())
									vid := strings.TrimSuffix(f.Name(), ext)
									localVideoIDs[vid] = struct{}{}
								}
							}

							for _, f := range files {
								if f.IsDir() {
									continue
								}
								fPath := filepath.Join(dPath, f.Name())
								fRel := dRel + "/" + f.Name()
								info, _ := f.Info()
								var fSize int64
								if info != nil {
									fSize = info.Size()
								}

								// Category 1: Partial / interrupted download fragments
								if isPartialNoiseFile(f.Name()) {
									items = append(items, domain.NoiseItem{
										ID:       nextID(),
										Category: "partial",
										Location: "local",
										Path:     fPath,
										RelPath:  fRel,
										Size:     fSize,
										Reason:   "下载中断分片或未合并流残留 (.part/.ytdl/.f*)",
									})
									continue
								}

								// Category 2: Orphan sidecar metadata where ID not in archive.txt AND no complete video file
								if vid, ok := extractSidecarVideoID(f.Name()); ok {
									_, inArchive := archivedIDs[vid]
									_, hasVideo := localVideoIDs[vid]
									if !inArchive && !hasVideo {
										items = append(items, domain.NoiseItem{
											ID:       nextID(),
											Category: "orphan_meta",
											Location: "local",
											Path:     fPath,
											RelPath:  fRel,
											Size:     fSize,
											Reason:   fmt.Sprintf("下载失败遗留的孤儿附属文件（ID %s 不在 archive.txt 且无视频）", vid),
										})
									}
								}
							}
						}
					}
				}
			}
		}
	}

	remoteScanned := false
	if includeRemote && rawCfg.WebDAV.Enabled && strings.TrimSpace(rawCfg.WebDAV.URL) != "" {
		if st := webdav.Probe(ctx, rawCfg.WebDAV); st.Online {
			if cli, err := webdav.NewClient(rawCfg.WebDAV); err == nil {
				remoteScanned = true
				remItems := scanRemoteWebDAVNoise(ctx, cli, st.RemotePath, nextID)
				items = append(items, remItems...)
			}
		}
	}

	var totalBytes int64
	for _, it := range items {
		totalBytes += it.Size
	}

	return domain.HygieneReport{
		ScannedAt:       time.Now().Format("2006-01-02 15:04:05"),
		LocalRoot:       outputRoot,
		RemoteScanned:   remoteScanned,
		GitIgnoreSynced: giSynced,
		TotalBytes:      totalBytes,
		Items:           items,
	}, nil
}

// CleanHygieneItems deletes only the selected item IDs from a fresh verification scan,
// then sweeps any newly-emptied local YYYYMMDD / YYYY folders.
func CleanHygieneItems(ctx context.Context, cfgMgr *config.Manager, selectedIDs []string, includeRemote bool) (domain.HygieneCleanResult, error) {
	report, err := ScanHygiene(ctx, cfgMgr, includeRemote)
	if err != nil {
		return domain.HygieneCleanResult{}, err
	}

	idSet := make(map[string]struct{}, len(selectedIDs))
	matchByPath := make(map[string]struct{}, len(selectedIDs))
	for _, s := range selectedIDs {
		idSet[s] = struct{}{}
		matchByPath[s] = struct{}{}
	}

	var cli *webdav.Client
	rawCfg := cfgMgr.GetRawConfig()
	if includeRemote && rawCfg.WebDAV.Enabled {
		cli, _ = webdav.NewClient(rawCfg.WebDAV)
	}

	var res domain.HygieneCleanResult
	res.GitIgnoreSynced = report.GitIgnoreSynced

	for _, it := range report.Items {
		_, okID := idSet[it.ID]
		_, okPath := matchByPath[it.Path]
		if len(selectedIDs) > 0 && !okID && !okPath {
			continue
		}

		if it.Location == "webdav" {
			if cli == nil {
				continue
			}
			if err := cli.Delete(ctx, it.Path); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("远端删除失败 %s: %v", it.RelPath, err))
				continue
			}
			res.RemovedCount++
			res.FreedBytes += it.Size
			continue
		}

		// Local safety check: ensure path is strictly inside outputRoot
		outRoot := cfgMgr.ResolveOutputRoot()
		if outRoot == "" || !isSubPath(outRoot, it.Path) {
			res.Errors = append(res.Errors, fmt.Sprintf("拒绝越界删除：%s", it.Path))
			continue
		}

		var rmErr error
		if it.IsDir {
			rmErr = os.RemoveAll(it.Path)
		} else {
			rmErr = os.Remove(it.Path)
		}
		if rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			res.Errors = append(res.Errors, fmt.Sprintf("删除失败 %s: %v", it.RelPath, rmErr))
			continue
		}
		res.RemovedCount++
		res.FreedBytes += it.Size
	}

	// Prune newly emptied YYYYMMDD and YYYY folders (never deleting <Category>/<Author>)
	pruneEmptyDateAndYearDirs(cfgMgr.ResolveOutputRoot())
	if res.Errors == nil {
		res.Errors = []string{}
	}
	return res, nil
}

// AutoCleanLocalNoise runs silent cleanup of all local noise categories during automated pipelines.
func AutoCleanLocalNoise(ctx context.Context, cfgMgr *config.Manager) (domain.HygieneCleanResult, error) {
	return CleanHygieneItems(ctx, cfgMgr, nil, false)
}

func scanRemoteWebDAVNoise(ctx context.Context, cli *webdav.Client, remoteRoot string, nextID func() string) []domain.NoiseItem {
	var out []domain.NoiseItem
	cats, err := cli.ListDir(ctx, remoteRoot)
	if err != nil {
		return nil
	}
	for _, cat := range cats {
		if !cat.IsDir || strings.HasPrefix(cat.Name, ".") {
			continue
		}
		authors, err := cli.ListDir(ctx, cat.RelPath)
		if err != nil {
			continue
		}
		for _, auth := range authors {
			if !auth.IsDir || strings.HasPrefix(auth.Name, ".") {
				continue
			}
			subList, err := cli.ListDir(ctx, auth.RelPath)
			if err != nil {
				continue
			}
			for _, sub := range subList {
				if sub.IsDir && sub.Name == ".ytb-archive-journal" {
					out = append(out, domain.NoiseItem{
						ID:       nextID(),
						Category: "remote_pending",
						Location: "webdav",
						Path:     sub.RelPath,
						RelPath:  strings.TrimPrefix(sub.RelPath, remoteRoot+"/"),
						IsDir:    true,
						Reason:   "远端 WebDAV 旧版归档恢复日志目录 (.ytb-archive-journal)",
					})
					continue
				}
				if sub.IsDir && yearFolderRe.MatchString(sub.Name) {
					dates, err := cli.ListDir(ctx, sub.RelPath)
					if err != nil {
						continue
					}
					for _, d := range dates {
						if !d.IsDir {
							continue
						}
						files, err := cli.ListDir(ctx, d.RelPath)
						if err != nil {
							continue
						}
						for _, f := range files {
							if !f.IsDir && strings.HasSuffix(strings.ToLower(f.Name), ".ytb-pending") {
								out = append(out, domain.NoiseItem{
									ID:       nextID(),
									Category: "remote_pending",
									Location: "webdav",
									Path:     f.RelPath,
									RelPath:  strings.TrimPrefix(f.RelPath, path.Clean(remoteRoot)+"/"),
									Size:     f.Size,
									Reason:   "远端 WebDAV 历史中断未完成临时文件 (.ytb-pending)",
								})
							}
						}
					}
				}
			}
		}
	}
	return out
}

func pruneEmptyDateAndYearDirs(outputRoot string) {
	if outputRoot == "" {
		return
	}
	cats, err := os.ReadDir(outputRoot)
	if err != nil {
		return
	}
	for _, cat := range cats {
		if !cat.IsDir() || strings.HasPrefix(cat.Name(), ".") {
			continue
		}
		authors, _ := os.ReadDir(filepath.Join(outputRoot, cat.Name()))
		for _, auth := range authors {
			if !auth.IsDir() || strings.HasPrefix(auth.Name(), ".") {
				continue
			}
			authDir := filepath.Join(outputRoot, cat.Name(), auth.Name())
			years, _ := os.ReadDir(authDir)
			for _, y := range years {
				if !y.IsDir() || !yearFolderRe.MatchString(y.Name()) {
					continue
				}
				yDir := filepath.Join(authDir, y.Name())
				dates, _ := os.ReadDir(yDir)
				for _, d := range dates {
					if !d.IsDir() {
						continue
					}
					dDir := filepath.Join(yDir, d.Name())
					if entries, e := os.ReadDir(dDir); e == nil && len(entries) == 0 {
						_ = os.Remove(dDir)
					}
				}
				if rem, e := os.ReadDir(yDir); e == nil && len(rem) == 0 {
					_ = os.Remove(yDir)
				}
			}
		}
	}
}

func isPartialNoiseFile(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".part") ||
		strings.Contains(lower, ".part-") ||
		strings.HasSuffix(lower, ".ytdl") ||
		strings.HasSuffix(lower, ".temp") ||
		strings.HasSuffix(lower, ".tmp") ||
		strings.HasSuffix(lower, ".ytb-pending") ||
		strings.HasSuffix(lower, ".legacy.bak") {
		return true
	}
	return partialStreamRe.MatchString(lower)
}

func extractSidecarVideoID(name string) (string, bool) {
	lower := strings.ToLower(name)
	// Sort longer suffixes first (e.g., .info.json before .json)
	suffixes := append([]string(nil), sidecarSuffixes...)
	sort.Slice(suffixes, func(i, j int) bool { return len(suffixes[i]) > len(suffixes[j]) })
	for _, suf := range suffixes {
		if strings.HasSuffix(lower, suf) && len(name) > len(suf) {
			return name[:len(name)-len(suf)], true
		}
	}
	return "", false
}

func calcDirSize(root string) int64 {
	var sum int64
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, iErr := d.Info(); iErr == nil {
			sum += info.Size()
		}
		return nil
	})
	return sum
}

func isSubPath(root, target string) bool {
	absRoot, e1 := filepath.Abs(root)
	absTarget, e2 := filepath.Abs(target)
	if e1 != nil || e2 != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
