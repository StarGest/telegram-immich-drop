package archives

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
	"github.com/ulikunitz/xz"
)

type Format string

const (
	Zip      Format = "zip"
	Rar      Format = "rar"
	SevenZip Format = "7z"
	Tar      Format = "tar"
	TarGz    Format = "tar.gz"
	TarBz2   Format = "tar.bz2"
	TarXz    Format = "tar.xz"
)

const (
	DefaultMaxFiles = 1000
	DefaultMaxTotal = 8 << 30
	DefaultMaxFile  = 2 << 30
)

var ErrLimitExceeded = errors.New("archives: extract limit exceeded")

type Entry struct {
	Name string
	Base string
	Path string
	Size int64
}

type Options struct {
	Dir      string
	Accept   func(name string) bool
	Progress func(Progress)
	MaxFiles int
	MaxTotal int64
	MaxFile  int64
}

type Progress struct {
	Files   int
	Bytes   int64
	Current string
}

const progressStep = 8 << 20

func Detect(name, mimeType string) (Format, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.HasSuffix(n, ".tar.gz"), strings.HasSuffix(n, ".tgz"):
		return TarGz, true
	case strings.HasSuffix(n, ".tar.bz2"), strings.HasSuffix(n, ".tbz2"), strings.HasSuffix(n, ".tbz"):
		return TarBz2, true
	case strings.HasSuffix(n, ".tar.xz"), strings.HasSuffix(n, ".txz"):
		return TarXz, true
	case strings.HasSuffix(n, ".tar"):
		return Tar, true
	case strings.HasSuffix(n, ".zip"):
		return Zip, true
	case strings.HasSuffix(n, ".rar"):
		return Rar, true
	case strings.HasSuffix(n, ".7z"):
		return SevenZip, true
	}

	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "application/zip", "application/x-zip-compressed", "multipart/x-zip":
		return Zip, true
	case "application/x-rar-compressed", "application/vnd.rar", "application/x-rar":
		return Rar, true
	case "application/x-7z-compressed":
		return SevenZip, true
	case "application/x-tar":
		return Tar, true
	}
	return "", false
}

func Extract(ctx context.Context, archivePath string, format Format, opts Options) ([]Entry, error) {
	if strings.TrimSpace(opts.Dir) == "" {
		return nil, errors.New("archives: no target dir")
	}
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = DefaultMaxFiles
	}
	if opts.MaxTotal <= 0 {
		opts.MaxTotal = DefaultMaxTotal
	}
	if opts.MaxFile <= 0 {
		opts.MaxFile = DefaultMaxFile
	}
	if err := os.MkdirAll(opts.Dir, 0o750); err != nil {
		return nil, fmt.Errorf("archives: mkdir: %w", err)
	}

	s := &sink{
		dir:      opts.Dir,
		accept:   opts.Accept,
		progress: opts.Progress,
		maxFiles: opts.MaxFiles,
		maxTotal: opts.MaxTotal,
		maxFile:  opts.MaxFile,
	}

	var err error
	switch format {
	case Zip:
		err = walkZip(ctx, archivePath, s)
	case Rar:
		err = walkRar(ctx, archivePath, s)
	case SevenZip:
		err = walkSevenZip(ctx, archivePath, s)
	case Tar:
		err = walkTarFile(ctx, archivePath, s)
	case TarGz:
		err = walkCompressedTar(ctx, archivePath, s, func(r io.Reader) (io.Reader, error) {
			return gzip.NewReader(r)
		})
	case TarBz2:
		err = walkCompressedTar(ctx, archivePath, s, func(r io.Reader) (io.Reader, error) {
			return bzip2.NewReader(r), nil
		})
	case TarXz:
		err = walkCompressedTar(ctx, archivePath, s, func(r io.Reader) (io.Reader, error) {
			return xz.NewReader(r)
		})
	default:
		err = fmt.Errorf("archives: unknown format %q", format)
	}
	if err != nil {
		return nil, err
	}
	return s.entries, nil
}

type sink struct {
	dir      string
	accept   func(string) bool
	progress func(Progress)
	maxFiles int
	maxTotal int64
	maxFile  int64

	seq     int
	total   int64
	inFile  int64
	entries []Entry
}

func (s *sink) report(files int, current string) {
	if s.progress == nil {
		return
	}
	s.progress(Progress{Files: files, Bytes: s.total + s.inFile, Current: current})
}

type progressWriter struct {
	w    io.Writer
	sink *sink
	name string
	next int64
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.sink.inFile += int64(n)
	if p.sink.progress != nil && p.sink.inFile >= p.next {
		p.next = p.sink.inFile + progressStep
		p.sink.report(len(p.sink.entries)+1, p.name)
	}
	return n, err
}

func (s *sink) add(ctx context.Context, name string, size int64, r io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.accept != nil && !s.accept(name) {
		return nil
	}
	if len(s.entries) >= s.maxFiles {
		return fmt.Errorf("%w: more than %d files", ErrLimitExceeded, s.maxFiles)
	}
	if size > 0 && (size > s.maxFile || s.total+size > s.maxTotal) {
		return fmt.Errorf("%w: file %q does not fit the limit", ErrLimitExceeded, name)
	}

	s.seq++
	base := safeName(name)
	// entry names come from the archive; safeName leaves a single path element, the check spells it out for scanners
	if strings.Contains(base, "..") {
		return fmt.Errorf("archives: unsafe name %q", name)
	}
	path := filepath.Join(s.dir, fmt.Sprintf("%04d_%s", s.seq, base))
	if !withinDir(path, s.dir) {
		return fmt.Errorf("archives: unsafe path %q", name)
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("archives: create file: %w", err)
	}

	limit := s.maxFile
	if rest := s.maxTotal - s.total; rest < limit {
		limit = rest
	}

	s.inFile = 0
	s.report(len(s.entries)+1, name)

	pw := &progressWriter{w: f, sink: s, name: name}
	n, copyErr := io.Copy(pw, io.LimitReader(r, limit+1))
	s.inFile = 0
	closeErr := f.Close()

	if copyErr != nil {
		_ = os.Remove(path)
		return fmt.Errorf("archives: extract %q: %w", name, copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(path)
		return fmt.Errorf("archives: close %q: %w", name, closeErr)
	}
	if n > limit {
		_ = os.Remove(path)
		return fmt.Errorf("%w: file %q is over the limit", ErrLimitExceeded, name)
	}

	s.total += n
	s.entries = append(s.entries, Entry{Name: name, Base: base, Path: path, Size: n})
	s.report(len(s.entries), "")
	return nil
}

func walkZip(ctx context.Context, path string, s *sink) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("archives: open zip: %w", err)
	}
	defer func() { _ = zr.Close() }()

	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.FileInfo().IsDir() || f.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("archives: open %q: %w", f.Name, err)
		}
		err = s.add(ctx, f.Name, int64(f.UncompressedSize64), rc)
		_ = rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func walkRar(ctx context.Context, path string, s *sink) error {
	rr, err := rardecode.OpenReader(path)
	if err != nil {
		return fmt.Errorf("archives: open rar: %w", err)
	}
	defer func() { _ = rr.Close() }()

	for {
		hdr, err := rr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("archives: read rar: %w", err)
		}
		if hdr.IsDir || hdr.LinkType != rardecode.LinkTypeNone {
			continue
		}
		if err := s.add(ctx, hdr.Name, hdr.UnPackedSize, rr); err != nil {
			return err
		}
	}
}

func walkSevenZip(ctx context.Context, path string, s *sink) error {
	sz, err := sevenzip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("archives: open 7z: %w", err)
	}
	defer func() { _ = sz.Close() }()

	for _, f := range sz.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.FileInfo().IsDir() || f.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("archives: open %q: %w", f.Name, err)
		}
		err = s.add(ctx, f.Name, int64(f.UncompressedSize), rc)
		_ = rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func walkTarFile(ctx context.Context, path string, s *sink) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("archives: open tar: %w", err)
	}
	defer func() { _ = f.Close() }()
	return walkTarReader(ctx, s, f)
}

func walkCompressedTar(ctx context.Context, path string, s *sink, wrap func(io.Reader) (io.Reader, error)) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("archives: open tarball: %w", err)
	}
	defer func() { _ = f.Close() }()

	inner, err := wrap(f)
	if err != nil {
		return fmt.Errorf("archives: decompress: %w", err)
	}
	return walkTarReader(ctx, s, inner)
}

func walkTarReader(ctx context.Context, s *sink, r io.Reader) error {
	tr := tar.NewReader(r)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("archives: read tar: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if err := s.add(ctx, hdr.Name, hdr.Size, tr); err != nil {
			return err
		}
	}
}

func safeName(name string) string {
	base := name
	base = strings.ReplaceAll(base, `\`, "/")
	base = strings.TrimRight(base, "/")
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}

	base = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return '_'
		}
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, base)

	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == ".." {
		base = "file"
	}

	if runes := []rune(base); len(runes) > 100 {
		ext := filepath.Ext(base)
		if len([]rune(ext)) > 20 {
			ext = ""
		}
		keep := 100 - len([]rune(ext))
		if keep < 1 {
			keep = 1
		}
		base = string(runes[:keep]) + ext
	}

	return base
}

func withinDir(path, dir string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
