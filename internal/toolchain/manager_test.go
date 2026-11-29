package toolchain

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"ytb-dl-tool/internal/config"
)

func TestResolveBinaryIgnoresSystemPath(t *testing.T) {
	tmp := t.TempDir()
	cfgMgr, err := config.NewManager(filepath.Join(tmp, "configs", "base.toml"))
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	binDir := filepath.Join(tmp, "bin")
	mgr := NewManager(cfgMgr, binDir, nil)

	for _, id := range []string{"yt-dlp", "ffmpeg", "ffprobe", "node", "git"} {
		res, src, ok := mgr.ResolveBinary(id)
		if ok || src != "missing" || res != "" {
			t.Fatalf("tool %s expected missing without OS PATH fallback, got path=%q src=%q ok=%v", id, res, src, ok)
		}
	}
}

func TestExtractTarGzDirectorySafeSymlinksAndHardlinks(t *testing.T) {
	tmp := t.TempDir()
	archivePath := filepath.Join(tmp, "dugite.tar.gz")

	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)

	// Add a hardlink BEFORE the target regular file to verify deferred hardlink resolution
	if err := tw.WriteHeader(&tar.Header{
		Name:     "libexec/git-core/git-remote-http",
		Typeflag: tar.TypeLink,
		Linkname: "libexec/git-core/git-remote-https",
	}); err != nil {
		t.Fatal(err)
	}

	writeReg := func(name, body string, mode int64) {
		b := []byte(body)
		if err := tw.WriteHeader(&tar.Header{
			Name:     name,
			Typeflag: tar.TypeReg,
			Mode:     mode,
			Size:     int64(len(b)),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(b); err != nil {
			t.Fatal(err)
		}
	}

	writeReg("./bin/git", "git-binary", 0o755)
	writeReg("libexec/git-core/git-remote-https", "https-helper", 0o755)

	if err := tw.WriteHeader(&tar.Header{
		Name:     "libexec/git-core/git-add",
		Typeflag: tar.TypeSymlink,
		Linkname: "../../bin/git",
	}); err != nil {
		t.Fatal(err)
	}

	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archivePath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(tmp, "out")
	if err := extractTarGzDirectorySafe(archivePath, dest); err != nil {
		t.Fatalf("extractTarGzDirectorySafe failed: %v", err)
	}

	gotGit, err := os.ReadFile(filepath.Join(dest, "bin", "git"))
	if err != nil || string(gotGit) != "git-binary" {
		t.Fatalf("unexpected bin/git: %q err=%v", string(gotGit), err)
	}
	gotHardlink, err := os.ReadFile(filepath.Join(dest, "libexec", "git-core", "git-remote-http"))
	if err != nil || string(gotHardlink) != "https-helper" {
		t.Fatalf("unexpected hardlink content: %q err=%v", string(gotHardlink), err)
	}
}
