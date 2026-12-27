package server

import (
	"crypto/rand"
	"errors"
	"regexp"
	"strings"
)

var communityID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
var credentialLine = regexp.MustCompile(`(?m)^[ \t]*-[ \t]+(DB_PASSWORD|POSTGRES_PASSWORD)=(.*)$`)

// Only the two list entries in the built-in Immich template are managed.
// Advanced users can replace both with their own matching values.
func immichSetup(content string) (string, error) {
	const marker = "{{AUTO_DB_PASSWORD}}"
	content = strings.ReplaceAll(content, "\r\n", "\n")
	matches := credentialLine.FindAllStringSubmatch(content, -1)
	if len(matches) == 0 && !strings.Contains(content, marker) {
		return content, nil // user-supplied YAML with a different secret mechanism
	}
	if len(matches) != 2 || matches[0][1] == matches[1][1] || matches[0][2] != matches[1][2] || len(strings.TrimSpace(matches[0][2])) < 16 {
		return "", errors.New("iki veritabanı parolası aynı olmalı ve en az 16 karakter içermeli")
	}
	if strings.Contains(content, marker) {
		if matches[0][2] != marker || strings.Count(content, marker) != 2 {
			return "", errors.New("otomatik parola yalnızca iki veritabanı alanında kullanılabilir")
		}
		content = strings.ReplaceAll(content, marker, rand.Text())
	}
	// The GitHub catalog ships the pair as ${DB_PASSWORD:-example}; replace the
	// two identical placeholders with a generated password when installing.
	value := strings.TrimSpace(matches[0][2])
	if strings.HasPrefix(value, "${DB_PASSWORD:-") && strings.HasSuffix(value, "}") {
		if strings.Count(content, value) != 2 {
			return "", errors.New("otomatik parola yalnızca iki veritabanı alanında kullanılabilir")
		}
		content = strings.ReplaceAll(content, value, rand.Text())
	}
	return content, nil
}
