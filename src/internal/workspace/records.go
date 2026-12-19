package workspace

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const IndexFilename = "index.csv"

var yearDirRe = regexp.MustCompile(`^20\d{2}$`)

type IndexRow struct {
	Date    string
	Title   string
	VideoID string
}

// ParseArchiveContent extracts non-empty trimmed lines (preserving first-seen order).
func ParseArchiveContent(raw []byte) []string {
	text := string(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	var out []string
	seen := make(map[string]struct{})
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; !dup {
			seen[trimmed] = struct{}{}
			out = append(out, trimmed)
		}
	}
	return out
}

// ExtractArchivedVideoIDs parses "youtube <ID>" or "<extractor> <ID>" lines into a lookup set.
func ExtractArchivedVideoIDs(raw []byte) map[string]struct{} {
	lines := ParseArchiveContent(raw)
	ids := make(map[string]struct{}, len(lines))
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			ids[fields[1]] = struct{}{}
		} else if len(fields) == 1 {
			ids[fields[0]] = struct{}{}
		}
	}
	return ids
}

// MergeArchiveBytes unions existing remote archive lines with local source archive lines.
func MergeArchiveBytes(existingRemote, incomingLocal []byte) []byte {
	var merged []string
	seen := make(map[string]struct{})
	for _, line := range append(ParseArchiveContent(existingRemote), ParseArchiveContent(incomingLocal)...) {
		if _, dup := seen[line]; !dup {
			seen[line] = struct{}{}
			merged = append(merged, line)
		}
	}
	if len(merged) == 0 {
		return nil
	}
	return []byte(strings.Join(merged, "\n") + "\n")
}

// ParseIndexCSV parses index.csv, safely recovering legacy unquoted comma titles (fields > 3)
// as well as legacy unescaped bare double-quote titles (e.g. `20231005,疲れを癒す"生"太もも,Lhooc86666M`).
func ParseIndexCSV(raw []byte) (rows []IndexRow, hadLegacyCommas bool, err error) {
	cleaned := bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(cleaned)) == 0 {
		return nil, false, nil
	}

	if strictRows, hadCommas, strictErr := parseIndexCSVStrict(cleaned); strictErr == nil {
		return strictRows, hadCommas, nil
	}

	order := make([]string, 0)
	byID := make(map[string]IndexRow)
	lines := strings.Split(strings.ReplaceAll(string(cleaned), "\r\n", "\n"), "\n")
	for lineIdx, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		var row IndexRow
		if singleRows, _, sErr := parseIndexCSVStrict([]byte(line + "\n")); sErr == nil && len(singleRows) == 1 {
			row = singleRows[0]
		} else {
			parsed, pErr := parseLegacyIndexLine(line)
			if pErr != nil {
				return nil, false, fmt.Errorf("索引 CSV 格式无效 (第 %d 行)：%w", lineIdx+1, pErr)
			}
			row = parsed
		}
		if _, exists := byID[row.VideoID]; !exists {
			order = append(order, row.VideoID)
		}
		byID[row.VideoID] = row
	}

	out := make([]IndexRow, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out, true, nil
}

func parseIndexCSVStrict(cleaned []byte) (rows []IndexRow, hadLegacyCommas bool, err error) {
	reader := csv.NewReader(bytes.NewReader(cleaned))
	reader.FieldsPerRecord = -1

	order := make([]string, 0)
	byID := make(map[string]IndexRow)

	for {
		fields, readErr := reader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, false, fmt.Errorf("索引 CSV 格式无效：%w", readErr)
		}
		if len(fields) == 0 {
			continue
		}
		if len(fields) < 3 || len(fields[0]) < 4 || !isFourDigits(fields[0][:4]) || strings.TrimSpace(fields[len(fields)-1]) == "" {
			return nil, false, fmt.Errorf("无法安全解析索引记录：%v", fields)
		}
		if len(fields) > 3 {
			hadLegacyCommas = true
		}
		vid := strings.TrimSpace(fields[len(fields)-1])
		row := IndexRow{
			Date:    strings.TrimSpace(fields[0]),
			Title:   strings.Join(fields[1:len(fields)-1], ","),
			VideoID: vid,
		}
		if _, exists := byID[vid]; !exists {
			order = append(order, vid)
		}
		byID[vid] = row
	}

	out := make([]IndexRow, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out, hadLegacyCommas, nil
}

func parseLegacyIndexLine(line string) (IndexRow, error) {
	firstComma := strings.IndexByte(line, ',')
	lastComma := strings.LastIndexByte(line, ',')
	if firstComma <= 0 || lastComma <= firstComma {
		return IndexRow{}, fmt.Errorf("无法安全解析索引记录：%s", line)
	}
	dateStr := strings.TrimSpace(line[:firstComma])
	vid := strings.TrimSpace(line[lastComma+1:])
	title := line[firstComma+1 : lastComma]
	if len(dateStr) < 4 || !isFourDigits(dateStr[:4]) || vid == "" {
		return IndexRow{}, fmt.Errorf("无法安全解析索引记录：%s", line)
	}
	return IndexRow{
		Date:    dateStr,
		Title:   title,
		VideoID: vid,
	}, nil
}

func FormatIndexCSV(rows []IndexRow) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	for _, r := range rows {
		if err := w.Write([]string{r.Date, r.Title, r.VideoID}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// MergeIndexCSV merges existing rows with incoming rows deduplicated by VideoID (incoming wins).
func MergeIndexCSV(existingRemote, incomingLocal []byte) ([]byte, error) {
	existingRows, _, err := ParseIndexCSV(existingRemote)
	if err != nil {
		return nil, err
	}
	incomingRows, _, err := ParseIndexCSV(incomingLocal)
	if err != nil {
		return nil, err
	}
	var order []string
	byID := make(map[string]IndexRow, len(existingRows)+len(incomingRows))
	for _, r := range append(existingRows, incomingRows...) {
		if _, ok := byID[r.VideoID]; !ok {
			order = append(order, r.VideoID)
		}
		byID[r.VideoID] = r
	}
	merged := make([]IndexRow, 0, len(order))
	for _, id := range order {
		merged = append(merged, byID[id])
	}
	return FormatIndexCSV(merged)
}

// UpsertLocalIndexRow updates <authorDir>/index.csv atomically with one video's metadata.
func UpsertLocalIndexRow(authorDir string, row IndexRow) error {
	indexPath := filepath.Join(authorDir, IndexFilename)
	raw, err := os.ReadFile(indexPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	existing, legacy, err := ParseIndexCSV(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", indexPath, err)
	}
	if legacy && len(raw) > 0 {
		bakPath := indexPath + ".legacy.bak"
		if _, stErr := os.Stat(bakPath); errors.Is(stErr, os.ErrNotExist) {
			_ = writeFileAtomic(bakPath, raw)
		}
	}

	var order []string
	byID := make(map[string]IndexRow, len(existing)+1)
	for _, item := range existing {
		if _, ok := byID[item.VideoID]; !ok {
			order = append(order, item.VideoID)
		}
		byID[item.VideoID] = item
	}
	if _, ok := byID[row.VideoID]; !ok {
		order = append(order, row.VideoID)
	}
	byID[row.VideoID] = row

	merged := make([]IndexRow, 0, len(order))
	for _, id := range order {
		merged = append(merged, byID[id])
	}
	encoded, err := FormatIndexCSV(merged)
	if err != nil {
		return err
	}
	return writeFileAtomic(indexPath, encoded)
}

// SyncLocalAuthorIndexes scans video/<category>/<author>/YYYY/YYYYMMDD/*.info.json
// for archived IDs missing from index.csv and updates index.csv immediately after download,
// ensuring Git sync has complete index.csv records even while FNOS WebDAV is offline.
func SyncLocalAuthorIndexes(outputRoot string, archiveFilename string) (int, error) {
	if strings.TrimSpace(outputRoot) == "" {
		return 0, nil
	}
	cats, err := os.ReadDir(outputRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}

	updatedAuthors := 0
	var syncErrs []string
	for _, cat := range cats {
		if !cat.IsDir() || strings.HasPrefix(cat.Name(), ".") {
			continue
		}
		catDir := filepath.Join(outputRoot, cat.Name())
		authors, err := os.ReadDir(catDir)
		if err != nil {
			continue
		}
		for _, author := range authors {
			if !author.IsDir() || strings.HasPrefix(author.Name(), ".") {
				continue
			}
			authorDir := filepath.Join(catDir, author.Name())
			changed, syncErr := syncSingleAuthorIndexFromInfoJSON(authorDir, archiveFilename)
			if syncErr != nil {
				syncErrs = append(syncErrs, fmt.Sprintf("%s/%s: %v", cat.Name(), author.Name(), syncErr))
				continue
			}
			if changed {
				updatedAuthors++
			}
		}
	}
	if len(syncErrs) > 0 {
		return updatedAuthors, errors.New(strings.Join(syncErrs, "；"))
	}
	return updatedAuthors, nil
}

func syncSingleAuthorIndexFromInfoJSON(authorDir string, archiveFilename string) (bool, error) {
	archiveBytes, err := os.ReadFile(filepath.Join(authorDir, archiveFilename))
	if err != nil {
		return false, nil
	}
	archivedIDs := ExtractArchivedVideoIDs(archiveBytes)
	if len(archivedIDs) == 0 {
		return false, nil
	}

	indexPath := filepath.Join(authorDir, IndexFilename)
	indexBytes, err := os.ReadFile(indexPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	existingRows, legacy, err := ParseIndexCSV(indexBytes)
	if err != nil {
		return false, err
	}

	var order []string
	byID := make(map[string]IndexRow, len(existingRows))
	for _, r := range existingRows {
		if _, ok := byID[r.VideoID]; !ok {
			order = append(order, r.VideoID)
		}
		byID[r.VideoID] = r
	}

	years, _ := os.ReadDir(authorDir)
	added := false
	for _, y := range years {
		if !y.IsDir() || !yearDirRe.MatchString(y.Name()) {
			continue
		}
		yDir := filepath.Join(authorDir, y.Name())
		dates, _ := os.ReadDir(yDir)
		for _, d := range dates {
			if !d.IsDir() || !strings.HasPrefix(d.Name(), y.Name()) {
				continue
			}
			dDir := filepath.Join(yDir, d.Name())
			files, _ := os.ReadDir(dDir)
			for _, f := range files {
				if f.IsDir() || !strings.HasSuffix(strings.ToLower(f.Name()), ".info.json") {
					continue
				}
				vid := strings.TrimSuffix(f.Name(), f.Name()[len(f.Name())-len(".info.json"):])
				if _, isArchived := archivedIDs[vid]; !isArchived {
					continue
				}
				if _, alreadyIndexed := byID[vid]; alreadyIndexed {
					continue
				}
				row, ok := parseInfoJSONForIndex(filepath.Join(dDir, f.Name()), d.Name(), vid)
				if !ok {
					continue
				}
				order = append(order, row.VideoID)
				byID[row.VideoID] = row
				added = true
			}
		}
	}

	if !added && !legacy {
		return false, nil
	}
	if legacy && len(indexBytes) > 0 {
		bakPath := indexPath + ".legacy.bak"
		if _, stErr := os.Stat(bakPath); errors.Is(stErr, os.ErrNotExist) {
			_ = writeFileAtomic(bakPath, indexBytes)
		}
	}

	merged := make([]IndexRow, 0, len(order))
	for _, id := range order {
		merged = append(merged, byID[id])
	}
	encoded, err := FormatIndexCSV(merged)
	if err != nil {
		return false, err
	}
	return true, writeFileAtomic(indexPath, encoded)
}

func parseInfoJSONForIndex(path string, fallbackDateDir string, fallbackID string) (IndexRow, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return IndexRow{}, false
	}
	var meta struct {
		ID         string `json:"id"`
		Title      string `json:"title"`
		UploadDate string `json:"upload_date"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return IndexRow{}, false
	}
	title := strings.TrimSpace(meta.Title)
	if title == "" {
		return IndexRow{}, false
	}
	vid := strings.TrimSpace(meta.ID)
	if vid == "" {
		vid = fallbackID
	}
	dateStr := strings.TrimSpace(meta.UploadDate)
	if len(dateStr) < 4 || !isFourDigits(dateStr[:4]) {
		partDate, _, _ := strings.Cut(fallbackDateDir, "_")
		dateStr = strings.TrimSpace(partDate)
	}
	if len(dateStr) < 4 || !isFourDigits(dateStr[:4]) {
		return IndexRow{}, false
	}
	return IndexRow{Date: dateStr, Title: title, VideoID: vid}, true
}

func isFourDigits(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := 0; i < 4; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
