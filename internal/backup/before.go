package backup

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Before saves a copy that is kept until the person deletes it, for a change that
// removes hours. It returns the path, which Restore takes.
func (b *Backups) Before(change string, now time.Time) (string, error) {
	if err := os.MkdirAll(b.Dir, 0o755); err != nil {
		return "", fmt.Errorf("no backup: %w", err)
	}
	path := filepath.Join(b.Dir, "before-"+change+"-"+now.Format("2006-01-02-150405")+".db")
	if err := b.db.CopyTo(path); err != nil {
		return "", fmt.Errorf("no backup in %s: %w", b.Dir, err)
	}
	return path, nil
}
