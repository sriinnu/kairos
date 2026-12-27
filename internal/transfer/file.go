// Package transfer carries everything in Kairos to another computer in one file.
package transfer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/kairos/internal/config"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/tracker"
)

const (
	// Extension is the end of the file's name.
	Extension = ".kairos"

	kind = "everything"
	// format goes up when an older Kairos would lose something from the file or
	// read it wrong.
	format      = 2 // 2: times of leave
	maxMemories = storage.MaxMemories
)

// envelope is the file. It is JSON, so that the hours can be read without Kairos
// too, if it comes to that.
type envelope struct {
	Kairos   string          `json:"kairos"`
	Format   int             `json:"format"`
	Created  time.Time       `json:"created"` // in the time zone of the hours
	Checksum string          `json:"checksum"`
	Data     json.RawMessage `json:"data"`
}

// Contents is what a file holds.
type Contents struct {
	Hours    *storage.Snapshot `json:"hours"`
	Settings config.Settings   `json:"settings"`
	// Archive is the months in the history folder, by file name.
	Archive map[string]string `json:"archive"`
	// Browser is what only the extension knows, such as the colors. It is missing
	// in a file from the command line.
	Browser json.RawMessage `json:"browser,omitempty"`

	Created time.Time `json:"-"`
}

func checksum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (c *Contents) encode() ([]byte, error) {
	if err := c.checkSizes(); err != nil {
		return nil, err
	}
	data, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileBytes {
		return nil, errFileSize
	}
	if err := checkJSON(data); err != nil {
		return nil, err
	}
	file, err := json.Marshal(envelope{Kairos: kind, Format: format, Created: c.Created, Checksum: checksum(data), Data: data})
	if len(file) > maxFileBytes {
		return nil, errFileSize
	}
	return file, err
}

var errTooManyMemories = fmt.Errorf("a transfer can contain at most %d assistant memories", maxMemories)

var errDamaged = errors.New("this file is damaged or not complete, so nothing was changed. Copy it again from the other computer")

// Read opens a file and refuses one that isn't whole.
func Read(file []byte) (*Contents, error) {
	if len(file) > maxFileBytes {
		return nil, errFileSize
	}
	file = bytes.TrimPrefix(file, []byte("\xef\xbb\xbf"))
	if bytes.HasPrefix(file, []byte("SQLite format 3")) {
		return nil, errors.New("this is a daily backup, not an export. Use \"kairos backup restore\" for it")
	}
	if !bytes.HasPrefix(bytes.TrimSpace(file), []byte("{")) {
		return nil, errors.New("this is not a file from Kairos. Choose one that ends in " + Extension)
	}
	var e envelope
	if err := json.Unmarshal(file, &e); err != nil {
		return nil, errDamaged
	}
	if e.Kairos != kind {
		return nil, errors.New("this is not a file from Kairos. Choose one that ends in " + Extension)
	}
	if e.Format > format {
		return nil, errors.New("this file comes from a newer Kairos. Update Kairos on this computer first")
	}
	var data bytes.Buffer
	if err := json.Compact(&data, e.Data); err != nil || checksum(data.Bytes()) != e.Checksum {
		return nil, errDamaged
	}
	if err := checkJSON(e.Data); err != nil {
		return nil, err
	}
	c := &Contents{Created: e.Created}
	if err := json.Unmarshal(e.Data, c); err != nil || c.Hours == nil {
		return nil, errDamaged
	}
	if err := c.check(); err != nil {
		return nil, fmt.Errorf("this file can't be used: %w", err)
	}
	return c, nil
}

func (c *Contents) check() error {
	if err := c.checkSizes(); err != nil {
		return err
	}
	for name, text := range c.Archive {
		if !archiveName.MatchString(name) {
			return fmt.Errorf("unknown archive %q", name)
		}
		if archiveMarkup.MatchString(text) {
			return fmt.Errorf("archive %s contains link or HTML markup. Keep the original and export a plain-text copy from the source computer", name)
		}
	}
	if err := c.Settings.Check(); err != nil {
		return err
	}
	if err := c.Hours.Check(); err != nil {
		return err
	}
	return tracker.CheckPreferences(c.Hours)
}
