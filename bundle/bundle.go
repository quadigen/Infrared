package bundle

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	formatVersion uint32 = 1
	footerSize           = 8 + 4 + 8 + 6*8 + sha256.Size
)

var footerMagic = [8]byte{'I', 'R', 'X', 'B', 'N', 'D', 'L', '1'}

var (
	ErrNotBundled = errors.New("executable does not contain an Infrared bundle")
	ErrBadBundle  = errors.New("invalid Infrared bundle")
)

type Asset struct {
	Name string
	Data []byte
}

type Input struct {
	NativeCode []byte
	Runtime    []byte
	Assets     []Asset
}

type footer struct {
	Magic         [8]byte
	Version       uint32
	HostSize      uint64
	NativeOffset  uint64
	NativeSize    uint64
	RuntimeOffset uint64
	RuntimeSize   uint64
	AssetsOffset  uint64
	AssetsSize    uint64
	Checksum      [sha256.Size]byte
}

type Executable struct {
	file       *os.File
	NativeCode []byte
	Runtime    []byte
	Assets     fs.FS
	HostSize   int64
}

func (e *Executable) Close() error {
	if e == nil || e.file == nil {
		return nil
	}
	err := e.file.Close()
	e.file = nil
	return err
}

func PackExecutable(hostExecutable, outputPath string, input Input) error {
	if len(input.Runtime) == 0 {
		return errors.New("bundle: runtime bytecode is empty")
	}
	if hostExecutable == "" || outputPath == "" {
		return errors.New("bundle: host and output paths are required")
	}

	host, err := os.Open(hostExecutable)
	if err != nil {
		return fmt.Errorf("bundle: open host executable: %w", err)
	}
	defer host.Close()

	hostInfo, err := host.Stat()
	if err != nil {
		return fmt.Errorf("bundle: stat host executable: %w", err)
	}
	if !hostInfo.Mode().IsRegular() {
		return errors.New("bundle: host executable is not a regular file")
	}

	assetsData, err := encodeAssets(input.Assets)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return fmt.Errorf("bundle: create output directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(outputPath), ".infrared-bundle-*")
	if err != nil {
		return fmt.Errorf("bundle: create temporary output: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	cleanup := func(cause error) error {
		_ = tmp.Close()
		return cause
	}

	hostSize := uint64(hostInfo.Size())
	if _, err := io.Copy(tmp, host); err != nil {
		return cleanup(fmt.Errorf("bundle: copy host: %w", err))
	}

	f := footer{
		Magic:         footerMagic,
		Version:       formatVersion,
		HostSize:      hostSize,
		NativeOffset:  hostSize,
		NativeSize:    uint64(len(input.NativeCode)),
		RuntimeOffset: hostSize + uint64(len(input.NativeCode)),
		RuntimeSize:   uint64(len(input.Runtime)),
	}
	f.AssetsOffset = f.RuntimeOffset + f.RuntimeSize
	f.AssetsSize = uint64(len(assetsData))

	hash := sha256.New()
	writeSection := func(data []byte) error {
		if len(data) == 0 {
			return nil
		}
		if _, err := tmp.Write(data); err != nil {
			return err
		}
		_, _ = hash.Write(data)
		return nil
	}
	if err := writeSection(input.NativeCode); err != nil {
		return cleanup(fmt.Errorf("bundle: write native section: %w", err))
	}
	if err := writeSection(input.Runtime); err != nil {
		return cleanup(fmt.Errorf("bundle: write runtime section: %w", err))
	}
	if err := writeSection(assetsData); err != nil {
		return cleanup(fmt.Errorf("bundle: write asset section: %w", err))
	}
	copy(f.Checksum[:], hash.Sum(nil))

	if err := binary.Write(tmp, binary.LittleEndian, f); err != nil {
		return cleanup(fmt.Errorf("bundle: write footer: %w", err))
	}
	if err := tmp.Sync(); err != nil {
		return cleanup(fmt.Errorf("bundle: sync output: %w", err))
	}
	mode := hostInfo.Mode().Perm()
	if mode&0111 == 0 {
		mode |= 0111
	}
	if err := tmp.Chmod(mode); err != nil {
		return cleanup(fmt.Errorf("bundle: set executable permissions: %w", err))
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("bundle: close output: %w", err)
	}
	if err := os.Rename(tmpName, outputPath); err != nil {
		return fmt.Errorf("bundle: replace output: %w", err)
	}
	return nil
}

func Open(path string) (*Executable, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Executable, error) {
		_ = file.Close()
		return nil, err
	}

	info, err := file.Stat()
	if err != nil {
		return fail(err)
	}
	if info.Size() < footerSize {
		return fail(ErrNotBundled)
	}
	data := make([]byte, footerSize)
	if _, err := file.ReadAt(data, info.Size()-footerSize); err != nil {
		return fail(fmt.Errorf("%w: read footer: %v", ErrBadBundle, err))
	}
	var f footer
	if err := binary.Read(bytes.NewReader(data), binary.LittleEndian, &f); err != nil {
		return fail(fmt.Errorf("%w: decode footer: %v", ErrBadBundle, err))
	}
	if f.Magic != footerMagic {
		return fail(ErrNotBundled)
	}
	if f.Version != formatVersion {
		return fail(fmt.Errorf("%w: unsupported version %d", ErrBadBundle, f.Version))
	}

	footerOffset := uint64(info.Size() - footerSize)
	nativeEnd, nativeOK := sectionEnd(f.NativeOffset, f.NativeSize, footerOffset)
	runtimeEnd, runtimeOK := sectionEnd(f.RuntimeOffset, f.RuntimeSize, footerOffset)
	assetsEnd, assetsOK := sectionEnd(f.AssetsOffset, f.AssetsSize, footerOffset)
	if f.HostSize > footerOffset ||
		f.NativeOffset != f.HostSize ||
		!nativeOK || f.RuntimeOffset != nativeEnd ||
		!runtimeOK || f.AssetsOffset != runtimeEnd ||
		!assetsOK || assetsEnd != footerOffset ||
		f.RuntimeSize == 0 {
		return fail(fmt.Errorf("%w: invalid section offsets", ErrBadBundle))
	}

	hash := sha256.New()
	for _, section := range [][2]uint64{
		{f.NativeOffset, f.NativeSize},
		{f.RuntimeOffset, f.RuntimeSize},
		{f.AssetsOffset, f.AssetsSize},
	} {
		if section[1] > 0 {
			if _, err := io.Copy(hash, io.NewSectionReader(file, int64(section[0]), int64(section[1]))); err != nil {
				return fail(fmt.Errorf("%w: hash sections: %v", ErrBadBundle, err))
			}
		}
	}
	if !bytes.Equal(hash.Sum(nil), f.Checksum[:]) {
		return fail(fmt.Errorf("%w: payload checksum mismatch", ErrBadBundle))
	}

	nativeCode, err := readSection(file, f.NativeOffset, f.NativeSize)
	if err != nil {
		return fail(err)
	}
	runtimeBytes, err := readSection(file, f.RuntimeOffset, f.RuntimeSize)
	if err != nil {
		return fail(err)
	}

	var assetsFS fs.FS
	if f.AssetsSize > 0 {
		reader, err := zip.NewReader(
			io.NewSectionReader(file, int64(f.AssetsOffset), int64(f.AssetsSize)),
			int64(f.AssetsSize),
		)
		if err != nil {
			return fail(fmt.Errorf("%w: open assets: %v", ErrBadBundle, err))
		}
		assetsFS = reader
	}

	return &Executable{
		file: file, NativeCode: nativeCode, Runtime: runtimeBytes,
		Assets: assetsFS, HostSize: int64(f.HostSize),
	}, nil
}

func sectionEnd(offset, size, limit uint64) (uint64, bool) {
	if offset > limit || size > limit-offset {
		return 0, false
	}
	return offset + size, true
}

func readSection(file *os.File, offset, size uint64) ([]byte, error) {
	if size == 0 {
		return nil, nil
	}
	if size > uint64(int(^uint(0)>>1)) {
		return nil, fmt.Errorf("%w: section is too large", ErrBadBundle)
	}
	data := make([]byte, int(size))
	if _, err := file.ReadAt(data, int64(offset)); err != nil {
		return nil, fmt.Errorf("%w: read section: %v", ErrBadBundle, err)
	}
	return data, nil
}

func encodeAssets(assets []Asset) ([]byte, error) {
	if len(assets) == 0 {
		return nil, nil
	}
	sorted := append([]Asset(nil), assets...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })

	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	seen := make(map[string]struct{}, len(sorted))
	for _, asset := range sorted {
		name := strings.ReplaceAll(asset.Name, "\\", "/")
		if !fs.ValidPath(name) || name == "." {
			_ = writer.Close()
			return nil, fmt.Errorf("bundle: invalid asset path %q", asset.Name)
		}
		if _, ok := seen[name]; ok {
			_ = writer.Close()
			return nil, fmt.Errorf("bundle: duplicate asset path %q", name)
		}
		seen[name] = struct{}{}

		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0644)
		entry, err := writer.CreateHeader(header)
		if err != nil {
			_ = writer.Close()
			return nil, fmt.Errorf("bundle: create asset %q: %w", name, err)
		}
		if _, err := entry.Write(asset.Data); err != nil {
			_ = writer.Close()
			return nil, fmt.Errorf("bundle: write asset %q: %w", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("bundle: finalize assets: %w", err)
	}
	return output.Bytes(), nil
}

func CollectLuauModules(root string) ([]Asset, error) {
	if root == "" {
		return nil, errors.New("bundle: module root is required")
	}
	var modules []Asset
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("bundle: symbolic links are not supported: %s", path)
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".infrared", "node_modules", "vendor", "dist":
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		name := entry.Name()
		if filepath.Ext(name) != ".luau" && filepath.Ext(name) != ".lua" && name != ".luaurc" {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		modules = append(modules, Asset{Name: filepath.ToSlash(relative), Data: data})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("bundle: collect Luau modules: %w", err)
	}
	if len(modules) == 0 {
		return nil, errors.New("bundle: no Luau module files found")
	}
	sort.Slice(modules, func(i, j int) bool { return modules[i].Name < modules[j].Name })
	return modules, nil
}

func CollectAssets(root string) ([]Asset, error) {
	if root == "" {
		return nil, nil
	}
	var assets []Asset
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("bundle: symbolic links are not supported: %s", path)
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		assets = append(assets, Asset{Name: filepath.ToSlash(relative), Data: data})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("bundle: collect assets: %w", err)
	}
	return assets, nil
}
