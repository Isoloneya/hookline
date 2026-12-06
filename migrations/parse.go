package migrations

import (
	"errors"
	"io/fs"
	"sort"
	"strings"
)

const (
	upMarker   = "-- +goose Up"
	downMarker = "-- +goose Down"
)

func Up(content string) (string, error) {
	start := strings.Index(content, upMarker)
	if start < 0 {
		return "", errors.New("migration has no Up section")
	}
	body := content[start+len(upMarker):]
	if end := strings.Index(body, downMarker); end >= 0 {
		body = body[:end]
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return "", errors.New("migration Up section is empty")
	}
	return body, nil
}

func Down(content string) (string, error) {
	start := strings.Index(content, downMarker)
	if start < 0 {
		return "", errors.New("migration has no Down section")
	}
	body := strings.TrimSpace(content[start+len(downMarker):])
	if body == "" {
		return "", errors.New("migration Down section is empty")
	}
	return body, nil
}

func Files(fsys fs.FS) ([]string, error) {
	names, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	return names, nil
}

func Version(name string) string {
	return strings.TrimSuffix(name, ".sql")
}
