package archives

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDetect(t *testing.T) {
	cases := []struct {
		name string
		mime string
		want Format
		ok   bool
	}{
		{"photos.zip", "", Zip, true},
		{"PHOTO.ZIP", "", Zip, true},
		{"backup.tar.gz", "", TarGz, true},
		{"backup.tgz", "", TarGz, true},
		{"backup.tar.bz2", "", TarBz2, true},
		{"backup.tar.xz", "", TarXz, true},
		{"backup.tar", "", Tar, true},
		{"photos.rar", "", Rar, true},
		{"photos.7z", "", SevenZip, true},
		{"document", "application/zip", Zip, true},
		{"document", "application/x-rar-compressed", Rar, true},
		{"document", "application/x-7z-compressed", SevenZip, true},
		{"photo.jpg", "image/jpeg", "", false},
		{"photo.zip", "image/jpeg", Zip, true},
		{"", "", "", false},
	}
	for _, c := range cases {
		got, ok := Detect(c.name, c.mime)
		if ok != c.ok || got != c.want {
			t.Errorf("Detect(%q, %q) = %q, %v; want %q, %v", c.name, c.mime, got, ok, c.want, c.ok)
		}
	}
}

func TestSafeName(t *testing.T) {
	cases := map[string]string{
		"photos/a.jpg":       "a.jpg",
		"../../etc/passwd":   "passwd",
		`..\..\evil.txt`:     "evil.txt",
		"/absolute/path.png": "path.png",
		"":                   "file",
		"..":                 "file",
		"a:b*c?.jpg":         "a_b_c_.jpg",
	}
	for in, wantSuffix := range cases {
		got := safeName(in)
		if !strings.HasSuffix(got, wantSuffix) {
			t.Errorf("safeName(%q) = %q, want suffix %q", in, got, wantSuffix)
		}
		if strings.ContainsAny(got, `/\:*?"<>|`) {
			t.Errorf("safeName(%q) = %q contains separators", in, got)
		}
	}
}

func TestExtractZipKeepsFilesInsideDir(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(t.TempDir(), "photos.zip")
	writeZip(t, archive, map[string]string{
		"photos/a.jpg":      "aaa",
		"../../evil.jpg":    "evil",
		"deep/nested/b.mp4": "bbbb",
		"notes.txt":         "text",
	})

	entries, err := Extract(context.Background(), archive, Zip, Options{
		Dir:    dir,
		Accept: func(name string) bool { return strings.HasSuffix(name, ".jpg") || strings.HasSuffix(name, ".mp4") },
	})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(entries))
	}
	for _, e := range entries {
		if !withinDir(e.Path, dir) {
			t.Errorf("entry %q escaped dir: %s", e.Name, e.Path)
		}
		if _, err := os.Stat(e.Path); err != nil {
			t.Errorf("entry %q missing: %v", e.Name, err)
		}
	}

	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil.jpg")); !os.IsNotExist(err) {
		t.Errorf("evil.jpg escaped the extraction dir")
	}
}

func TestExtractTarSkipsLinksAndDirs(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(t.TempDir(), "photos.tar")
	writeTar(t, archive, []tarEntry{
		{name: "photos/", typ: tar.TypeDir},
		{name: "photos/a.jpg", typ: tar.TypeReg, body: "aaa"},
		{name: "link.jpg", typ: tar.TypeSymlink, link: "/etc/passwd"},
		{name: "hard.jpg", typ: tar.TypeLink, link: "photos/a.jpg"},
	})

	entries, err := Extract(context.Background(), archive, Tar, Options{Dir: dir})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1: %+v", len(entries), entries)
	}
	if !strings.HasSuffix(entries[0].Name, "a.jpg") {
		t.Errorf("entry = %q, want a.jpg", entries[0].Name)
	}
}

func TestExtractTarGz(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(t.TempDir(), "photos.tar.gz")
	writeTarGz(t, archive, []tarEntry{{name: "a.jpg", typ: tar.TypeReg, body: "jpeg"}})

	entries, err := Extract(context.Background(), archive, TarGz, Options{Dir: dir})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if len(entries) != 1 || entries[0].Size != 4 {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestExtractReportsProgress(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "progress.zip")
	writeZip(t, archive, map[string]string{
		"a.jpg": strings.Repeat("x", 100),
		"b.jpg": strings.Repeat("y", 200),
	})

	var last Progress
	calls := 0
	_, err := Extract(context.Background(), archive, Zip, Options{
		Dir: t.TempDir(),
		Progress: func(p Progress) {
			last = p
			calls++
		},
	})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if calls < 2 {
		t.Errorf("progress calls = %d, want >= 2", calls)
	}
	if last.Files != 2 || last.Bytes != 300 || last.Current != "" {
		t.Errorf("last progress = %+v, want files=2 bytes=300", last)
	}
}

func TestExtractLimitFiles(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "many.zip")
	writeZip(t, archive, map[string]string{"a.jpg": "a", "b.jpg": "b"})

	_, err := Extract(context.Background(), archive, Zip, Options{Dir: t.TempDir(), MaxFiles: 1})
	if !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("err = %v, want ErrLimitExceeded", err)
	}
}

func TestExtractLimitBytes(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "big.zip")
	writeZip(t, archive, map[string]string{"a.jpg": strings.Repeat("x", 100)})

	_, err := Extract(context.Background(), archive, Zip, Options{Dir: t.TempDir(), MaxFile: 10})
	if !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("err = %v, want ErrLimitExceeded", err)
	}
}

func TestExtractCanceled(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "a.zip")
	writeZip(t, archive, map[string]string{"a.jpg": "a"})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Extract(ctx, archive, Zip, Options{Dir: t.TempDir()}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestExtractBrokenArchive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.zip")
	if err := os.WriteFile(path, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Extract(context.Background(), path, Zip, Options{Dir: t.TempDir()}); err == nil {
		t.Fatal("want error for broken archive")
	}
}

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

type tarEntry struct {
	name string
	typ  byte
	body string
	link string
}

func writeTar(t *testing.T, path string, entries []tarEntry) {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: 0o600}
		if e.typ == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		if e.link != "" {
			hdr.Linkname = e.link
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if e.typ == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeTarGz(t *testing.T, path string, entries []tarEntry) {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: 0o600, Size: int64(len(e.body))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}
