package ember

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"
)

type manifest struct {
	Dependencies     map[string]any `toml:"dependencies"`
	DevDependencies  map[string]any `toml:"dev-dependencies"`
	PeerDependencies map[string]any `toml:"peer-dependencies"`
}

func HasDependencies(root string) (bool, error) {
	data, err := os.ReadFile(filepath.Join(root, "ember.toml"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	var parsed manifest
	if err := toml.Unmarshal(data, &parsed); err != nil {
		return false, fmt.Errorf("parse ember.toml: %w", err)
	}
	return len(parsed.Dependencies)+len(parsed.DevDependencies)+len(parsed.PeerDependencies) > 0, nil
}

func Run(root string, args ...string) error {
	executable, err := exec.LookPath("embr")
	if err != nil {
		return fmt.Errorf("Ember package manager is not installed: install embr from https://github.com/ember-luau/ember and make sure it is on PATH")
	}
	command := exec.Command(executable, args...)
	command.Dir = root
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("embr %v failed: %w", args, err)
	}
	return nil
}

func InstallIfNeeded(root string) (bool, error) {
	hasDependencies, err := HasDependencies(root)
	if err != nil || !hasDependencies {
		return false, err
	}
	if err := Run(root, "install"); err != nil {
		return false, err
	}
	return true, nil
}
