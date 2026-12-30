package backup

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/kairos/internal/privatefile"
)

// Before saves a copy that is kept until the person deletes it, for a change that
// removes hours. It returns the path, which Restore takes.
func (b *Backups) Before(change string, now time.Time) (string, error) {
	if err := privatefile.Dir(b.Dir); err != nil {
		return "", fmt.Errorf("no backup: %w", err)
	}
	path := filepath.Join(b.Dir, "before-"+change+"-"+now.Format("2006-01-02-150405")+".db")
	if err := b.db.CopyTo(path); err != nil {
		return "", fmt.Errorf("no backup in %s: %w", b.Dir, err)
	}
	return path, nil
}
