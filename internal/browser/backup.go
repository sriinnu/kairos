package browser

import "github.com/kairos/internal/backup"

// Backup is where the copies of the hours are.
type Backup struct {
	Dir    string `json:"dir"`
	Count  int    `json:"count"`
	Last   string `json:"last"`   // YYYY-MM-DD, or empty
	Folder string `json:"folder"` // for the second copy, or empty
}

func (s *Service) Backup() (*Backup, error) {
	settings, err := s.backups.Settings()
	if err != nil {
		return nil, err
	}
	days, err := backup.List(s.backups.Dir)
	if err != nil {
		return nil, err
	}
	result := &Backup{Dir: s.backups.Dir, Count: len(days), Folder: settings.Folder}
	if len(days) > 0 {
		result.Last = days[0]
	}
	return result, nil
}

// SetBackups turns on the daily copy. It is saved before the first request of the
// day changes anything.
func (s *Service) SetBackups(b *backup.Backups) {
	s.backups = b
	if err := b.Daily(s.now()); err != nil {
		s.backupProblem = err.Error()
	}
}
