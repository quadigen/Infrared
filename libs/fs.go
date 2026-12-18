package libs

import (
	"errors"
	"os"
)

type FileSystem struct{}

func (FileSystem) ReadFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (FileSystem) WriteFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0644)
}

func (FileSystem) Exists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

func (FileSystem) RemoveFile(path string) error {
	return os.Remove(path)
}

func (FileSystem) CreateDir(path string) error {
	return os.Mkdir(path, 0755)
}

func (FileSystem) RemoveDir(path string) error {
	return os.RemoveAll(path)
}

func (FileSystem) ListDir(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}

	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names, nil
}
