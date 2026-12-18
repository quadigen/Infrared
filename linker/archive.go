package linker

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"path"
	"strings"
)

var archiveMagic = [8]byte{'I', 'R', 'N', 'A', 'T', 'V', '1', 0}

const (
	maxArchiveObjects = 4096
	maxObjectNameSize = 4096
	maxObjectDataSize = 512 << 20
)

type Object struct {
	Name string
	Data []byte
}

func Encode(objects []Object) ([]byte, error) {
	if len(objects) == 0 {
		return nil, fmt.Errorf("linker: archive contains no object files")
	}
	if len(objects) > maxArchiveObjects {
		return nil, fmt.Errorf("linker: too many object files")
	}

	var payload bytes.Buffer
	_ = binary.Write(&payload, binary.LittleEndian, uint32(len(objects)))
	seen := make(map[string]struct{}, len(objects))

	for i, object := range objects {
		name := strings.ReplaceAll(object.Name, "\\", "/")
		if name == "" {
			name = fmt.Sprintf("object-%d.o", i)
		}
		name = path.Clean(name)
		if name == "." || strings.HasPrefix(name, "/") || name == ".." || strings.HasPrefix(name, "../") {
			return nil, fmt.Errorf("linker: invalid object name %q", object.Name)
		}
		if len(name) > maxObjectNameSize {
			return nil, fmt.Errorf("linker: object name is too long: %q", name)
		}
		if len(object.Data) == 0 || len(object.Data) > maxObjectDataSize {
			return nil, fmt.Errorf("linker: object %q has invalid size %d", name, len(object.Data))
		}
		if _, exists := seen[name]; exists {
			return nil, fmt.Errorf("linker: duplicate object name %q", name)
		}
		seen[name] = struct{}{}

		_ = binary.Write(&payload, binary.LittleEndian, uint32(len(name)))
		_ = binary.Write(&payload, binary.LittleEndian, uint64(len(object.Data)))
		_, _ = io.WriteString(&payload, name)
		_, _ = payload.Write(object.Data)
	}

	sum := sha256.Sum256(payload.Bytes())
	result := make([]byte, 0, len(archiveMagic)+payload.Len()+len(sum))
	result = append(result, archiveMagic[:]...)
	result = append(result, payload.Bytes()...)
	result = append(result, sum[:]...)
	return result, nil
}

// Decode validates and extracts an Infrared native-object archive.
func Decode(data []byte) ([]Object, error) {
	minimum := len(archiveMagic) + 4 + sha256.Size
	if len(data) < minimum || !bytes.Equal(data[:len(archiveMagic)], archiveMagic[:]) {
		return nil, fmt.Errorf("linker: invalid native-object archive magic")
	}

	payload := data[len(archiveMagic) : len(data)-sha256.Size]
	expected := data[len(data)-sha256.Size:]
	actual := sha256.Sum256(payload)
	if !bytes.Equal(actual[:], expected) {
		return nil, fmt.Errorf("linker: native-object archive checksum mismatch")
	}

	reader := bytes.NewReader(payload)
	var count uint32
	if err := binary.Read(reader, binary.LittleEndian, &count); err != nil {
		return nil, fmt.Errorf("linker: read object count: %w", err)
	}
	if count == 0 || count > maxArchiveObjects {
		return nil, fmt.Errorf("linker: invalid object count %d", count)
	}

	objects := make([]Object, 0, count)
	seen := make(map[string]struct{}, count)
	for i := uint32(0); i < count; i++ {
		var nameSize uint32
		var dataSize uint64
		if err := binary.Read(reader, binary.LittleEndian, &nameSize); err != nil {
			return nil, fmt.Errorf("linker: read object %d name size: %w", i, err)
		}
		if err := binary.Read(reader, binary.LittleEndian, &dataSize); err != nil {
			return nil, fmt.Errorf("linker: read object %d data size: %w", i, err)
		}
		if nameSize == 0 || nameSize > maxObjectNameSize || dataSize == 0 || dataSize > maxObjectDataSize {
			return nil, fmt.Errorf("linker: object %d has invalid lengths", i)
		}
		if uint64(reader.Len()) < uint64(nameSize)+dataSize {
			return nil, fmt.Errorf("linker: truncated object %d", i)
		}

		nameBytes := make([]byte, nameSize)
		if _, err := io.ReadFull(reader, nameBytes); err != nil {
			return nil, fmt.Errorf("linker: read object %d name: %w", i, err)
		}
		name := string(nameBytes)
		clean := path.Clean(name)
		if clean != name || strings.HasPrefix(name, "/") || name == ".." || strings.HasPrefix(name, "../") {
			return nil, fmt.Errorf("linker: invalid object name %q", name)
		}
		if _, exists := seen[name]; exists {
			return nil, fmt.Errorf("linker: duplicate object name %q", name)
		}
		seen[name] = struct{}{}

		objectData := make([]byte, int(dataSize))
		if _, err := io.ReadFull(reader, objectData); err != nil {
			return nil, fmt.Errorf("linker: read object %q: %w", name, err)
		}
		objects = append(objects, Object{Name: name, Data: objectData})
	}
	if reader.Len() != 0 {
		return nil, fmt.Errorf("linker: unexpected trailing archive data")
	}
	return objects, nil
}
