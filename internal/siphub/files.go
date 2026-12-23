package siphub

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Load reads a private owner configuration. It rejects unknown fields and
// trailing data to avoid silently accepting a misspelled policy.
func Load(path string) (Configuration, error) {
	var config Configuration
	info, err := os.Lstat(path)
	if err != nil {
		return config, err
	}
	if !info.Mode().IsRegular() {
		return config, errors.New("SIP configuration must be a regular file")
	}
	if info.Mode().Perm()&0077 != 0 {
		return config, errors.New("SIP configuration must be owner-only")
	}
	file, err := os.Open(path)
	if err != nil {
		return config, err
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 256<<10))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&config); err != nil {
		return config, err
	}
	var trailing any
	if err = decoder.Decode(&trailing); err != io.EOF {
		return config, errors.New("unexpected trailing SIP configuration")
	}
	return config, config.Validate()
}

// WriteAsteriskFiles prepares a new, private generation of PBX includes.
// A single directory rename publishes both files together. The caller can
// point Asterisk at this generation after success.
func WriteAsteriskFiles(config Configuration, directory string) error {
	pjsip, plan, err := RenderAsterisk(config)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(directory); !errors.Is(err, os.ErrNotExist) {
		return errors.New("SIP generation directory already exists")
	}
	stage, err := os.MkdirTemp(filepath.Dir(directory), ".sip-")
	if err != nil {
		return err
	}
	defer func() {
		_ = os.Remove(filepath.Join(stage, "pjsip_nassimhub.conf"))
		_ = os.Remove(filepath.Join(stage, "extensions_nassimhub.conf"))
		_ = os.Remove(stage)
	}()
	for name, content := range map[string]string{"pjsip_nassimhub.conf": pjsip, "extensions_nassimhub.conf": plan} {
		file, err := os.OpenFile(filepath.Join(stage, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, writeErr := file.WriteString(content)
		if err = errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
			return err
		}
	}
	return os.Rename(stage, directory)
}
