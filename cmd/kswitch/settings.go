package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/hzhq1255/kswitch/internal/library"
)

const defaultSettings = "{\n  \"language\": \"zh-CN\"\n}\n"

type settings struct {
	Language string `json:"language"`
}

func loadLanguage(root string) (language, error) {
	store, err := library.New(root)
	if err != nil {
		return english, err
	}
	path := filepath.Join(store.Root, library.SettingsFilename)
	data, err := readSettings(path)
	if errors.Is(err, os.ErrNotExist) {
		data, err = initializeSettings(store.Root, path)
	}
	if err != nil {
		return english, fmt.Errorf("读取配置 / read settings %q: %w", path, err)
	}
	prefs := &settings{Language: "zh-CN"}
	if err := json.Unmarshal(data, &prefs); err != nil {
		return english, fmt.Errorf("配置 JSON 无效 / invalid settings JSON %q: %w", path, err)
	}
	if prefs == nil {
		return english, fmt.Errorf("配置必须是 JSON 对象 / settings must be a JSON object: %q", path)
	}
	lang, err := selectLanguage(prefs.Language)
	if err != nil {
		return english, fmt.Errorf("%s: %w", path, err)
	}
	return lang, nil
}

func readSettings(path string) ([]byte, error) {
	dir, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	if !dir.IsDir() {
		return nil, errors.New("配置目录必须是普通目录 / settings directory must not be a symlink")
	}
	file, err := os.OpenFile(path, syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() {
		return nil, errors.New("配置必须是普通文件 / settings must be a regular file")
	}
	const maxSettingsBytes = 64 << 10
	data, err := io.ReadAll(io.LimitReader(file, maxSettingsBytes+1))
	if len(data) > maxSettingsBytes {
		return nil, errors.New("配置超过 64 KiB / settings exceed 64 KiB")
	}
	return data, err
}

func initializeSettings(root, path string) ([]byte, error) {
	if err := os.MkdirAll(filepath.Dir(root), 0700); err != nil {
		return nil, err
	}
	// The default library and settings share a directory. Coordinate with
	// restore so it cannot replace the directory while we publish settings.
	var data []byte
	err := library.Lock(root+".lock", func() error {
		current, err := readSettings(path)
		if !errors.Is(err, os.ErrNotExist) {
			data = current
			return err
		}
		if err := os.Mkdir(root, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		file, err := os.CreateTemp(root, ".kswitch-settings-")
		if err != nil {
			return err
		}
		defer os.Remove(file.Name())
		_, writeErr := io.WriteString(file, defaultSettings)
		if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
			return err
		}
		// Publish the complete file without overwriting an existing preference.
		if err := os.Link(file.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		if err := errors.Join(syncDirectory(root), syncDirectory(filepath.Dir(root))); err != nil {
			return err
		}
		data, err = readSettings(path)
		return err
	})
	return data, err
}
