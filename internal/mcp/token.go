package mcp

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/kairos/internal/privatefile"
)

// Keep the token with the OS user, even when Kairos runs in a shared project.
func localToken() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".kairos-mcp")
	if err := privatefile.Dir(dir); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "token")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		token := rand.Text()
		_, writeErr := f.WriteString(token + "\n")
		if err := errors.Join(writeErr, f.Close()); err != nil {
			os.Remove(path)
			return "", err
		}
		return token, nil
	}
	if !errors.Is(err, os.ErrExist) {
		return "", err
	}
	f, err = privatefile.OpenRegular(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if err := privatefile.Restrict(f, info); err != nil {
		return "", err
	}
	data, err := io.ReadAll(io.LimitReader(f, 130))
	if err != nil {
		return "", err
	}
	if !regexp.MustCompile("^[A-Z2-7]{26,128}\\n$").Match(data) {
		return "", errors.New("invalid ~/.kairos-mcp/token; stop Kairos MCP, remove that file and restart the server")
	}
	return string(data[:len(data)-1]), nil
}
