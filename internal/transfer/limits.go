package transfer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/kairos/internal/privatefile"
)

const (
	maxFileBytes       = 16 << 20 // Also checked before File.text in extension/move.js.
	maxTextBytes       = 1 << 20
	maxItems           = 50_000
	maxTotalItems      = 150_000
	maxPreferenceBytes = 64 << 10
)

var errFileSize = errors.New("a Kairos transfer file can be at most 16 MiB")

// ReadFile bounds both the initial file and any growth while it is open.
func ReadFile(path string) ([]byte, error) {
	return readLimited(path, maxFileBytes)
}

func readLimited(path string, limit int64) ([]byte, error) {
	f, err := privatefile.OpenRegular(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > limit {
		return nil, errFileSize
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, errFileSize
	}
	return data, err
}

// A short array of empty objects on disk can expand into a large slice of
// typed rows. Count items before allocating rows, including nested breaks.
func checkJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	type collection struct {
		array   bool
		entries int
	}
	var stack []collection
	total := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errDamaged
		}
		switch tok {
		case json.Delim(']'), json.Delim('}'):
			stack = stack[:len(stack)-1]
			continue
		}
		if len(stack) > 0 {
			parent := &stack[len(stack)-1]
			parent.entries++
			if parent.array {
				total++
				if parent.entries > maxItems || total > maxTotalItems {
					return fmt.Errorf("a transfer supports at most %d items per list and %d in all lists together", maxItems, maxTotalItems)
				}
			} else if parent.entries > 2*maxItems { // key and value
				return fmt.Errorf("a transfer object can have at most %d fields", maxItems)
			}
		}
		if s, ok := tok.(string); ok && len(s) > maxTextBytes {
			return errors.New("each text field or archive month can be at most 1 MiB")
		}
		if tok == json.Delim('[') || tok == json.Delim('{') {
			if len(stack) >= 64 {
				return errors.New("transfer data is nested too deeply")
			}
			stack = append(stack, collection{array: tok == json.Delim('[')})
		}
	}
}

func (c *Contents) checkSizes() error {
	if len(c.Hours.Memories) > maxMemories {
		return errTooManyMemories
	}
	for _, m := range c.Hours.Memories {
		if err := m.Check(); err != nil {
			return err
		}
	}
	if len(c.Archive) > 1200 {
		return errors.New("a transfer can have at most 1,200 archived months")
	}
	if len(c.Hours.Preferences) > 256 {
		return errors.New("a transfer can have at most 256 preferences")
	}
	for _, value := range c.Hours.Preferences {
		if len(value) > maxPreferenceBytes {
			return errors.New("each transferred preference can be at most 64 KiB")
		}
	}
	return nil
}
