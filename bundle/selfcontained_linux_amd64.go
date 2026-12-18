//go:build linux && amd64

package bundle

import (
	"bytes"
	"crypto/sha256"
	"debug/elf"
	_ "embed"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed selfcontained_launcher_linux_amd64.txt
var selfContainedLauncherC []byte

const selfContainedFooterSize = 8 + 8 + 8 + 2 + 256 + sha256.Size

func PackSelfContainedLinux(outputPath, runtimePath, sharedLibraryPath string) error {
	runtimeFile, err := elf.Open(runtimePath)
	if err != nil {
		return fmt.Errorf("bundle: inspect runtime ELF: %w", err)
	}
	defer runtimeFile.Close()
	if runtimeFile.Class != elf.ELFCLASS64 || runtimeFile.Data != elf.ELFDATA2LSB || runtimeFile.Machine != elf.EM_X86_64 {
		return fmt.Errorf("bundle: self-contained launcher supports Linux x86-64 runtime ELF files only")
	}
	if runtimeFile.Type != elf.ET_EXEC && runtimeFile.Type != elf.ET_DYN {
		return fmt.Errorf("bundle: runtime is not an executable ELF")
	}

	libraryFile, err := elf.Open(sharedLibraryPath)
	if err != nil {
		return fmt.Errorf("bundle: inspect native shared library: %w", err)
	}
	defer libraryFile.Close()
	if libraryFile.Class != elf.ELFCLASS64 || libraryFile.Data != elf.ELFDATA2LSB ||
		libraryFile.Machine != elf.EM_X86_64 || libraryFile.Type != elf.ET_DYN {
		return fmt.Errorf("bundle: native library must be an x86-64 ELF shared object")
	}
	names, err := libraryFile.DynString(elf.DT_SONAME)
	if err != nil || len(names) == 0 {
		return fmt.Errorf("bundle: native shared library has no SONAME")
	}
	libraryName := names[0]
	if libraryName == "" || filepath.Base(libraryName) != libraryName ||
		libraryName == "." || libraryName == ".." || len(libraryName) > 255 {
		return fmt.Errorf("bundle: invalid shared-library SONAME %q", libraryName)
	}

	runtimeData, err := os.ReadFile(runtimePath)
	if err != nil {
		return fmt.Errorf("bundle: read runtime executable: %w", err)
	}
	libraryData, err := os.ReadFile(sharedLibraryPath)
	if err != nil {
		return fmt.Errorf("bundle: read native shared library: %w", err)
	}
	if len(runtimeData) == 0 || len(libraryData) == 0 {
		return fmt.Errorf("bundle: runtime executable and native shared library must not be empty")
	}

	digest := sha256.New()
	_, _ = digest.Write(runtimeData)
	_, _ = digest.Write(libraryData)
	fingerprint := digest.Sum(nil)

	footer := make([]byte, selfContainedFooterSize)
	copy(footer[:8], []byte{'I', 'R', 'S', 'K', 'I', 'A', '1', 0})
	binary.LittleEndian.PutUint64(footer[8:16], uint64(len(runtimeData)))
	binary.LittleEndian.PutUint64(footer[16:24], uint64(len(libraryData)))
	binary.LittleEndian.PutUint16(footer[24:26], uint16(len(libraryName)))
	copy(footer[26:282], libraryName)
	copy(footer[282:], fingerprint)

	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return fmt.Errorf("bundle: create output directory: %w", err)
	}
	temporary, err := os.CreateTemp(filepath.Dir(outputPath), ".infrared-self-contained-*")
	if err != nil {
		return fmt.Errorf("bundle: create self-contained output: %w", err)
	}
	temporaryPath := temporary.Name()
	_ = temporary.Close()
	_ = os.Remove(temporaryPath)
	defer os.Remove(temporaryPath)

	compiler, err := exec.LookPath("cc")
	if err != nil {
		compiler, err = exec.LookPath("clang")
	}
	if err != nil {
		compiler, err = exec.LookPath("gcc")
	}
	if err != nil {
		return fmt.Errorf("bundle: compiling the self-contained launcher requires cc, clang, or gcc on PATH")
	}

	command := exec.Command(compiler, "-O2", "-s", "-x", "c", "-o", temporaryPath, "-")
	command.Stdin = bytes.NewReader(selfContainedLauncherC)
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("bundle: compile self-contained launcher: %w: %s", err, strings.TrimSpace(string(output)))
	}

	file, err := os.OpenFile(temporaryPath, os.O_WRONLY|os.O_APPEND, 0755)
	if err != nil {
		return fmt.Errorf("bundle: open self-contained launcher: %w", err)
	}
	write := func(data []byte) error {
		_, err := io.Copy(file, bytes.NewReader(data))
		return err
	}
	for _, section := range [][]byte{runtimeData, libraryData, footer} {
		if err := write(section); err != nil {
			_ = file.Close()
			return fmt.Errorf("bundle: append self-contained payload: %w", err)
		}
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("bundle: sync self-contained executable: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("bundle: close self-contained executable: %w", err)
	}
	if err := os.Chmod(temporaryPath, 0755); err != nil {
		return fmt.Errorf("bundle: chmod self-contained executable: %w", err)
	}
	if err := os.Rename(temporaryPath, outputPath); err != nil {
		return fmt.Errorf("bundle: publish self-contained executable: %w", err)
	}
	return nil
}
