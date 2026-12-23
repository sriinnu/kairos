package tracker

import (
	"fmt"
	"strings"
	"time"

	"github.com/kairos/internal/storage"
)

const maxProjectName = 100

// ProjectName tidies the name of a project or client. A name that differs only in
// upper and lower case from one in use is taken as that one.
func (t *Tracker) ProjectName(name string) (string, error) {
	name, err := tidyProject(name)
	if err != nil {
		return "", err
	}
	known, err := t.db.Projects()
	if err != nil {
		return "", err
	}
	for _, other := range known {
		if strings.EqualFold(name, other) {
			return other, nil
		}
	}
	return name, nil
}

func tidyProject(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if len([]rune(name)) > maxProjectName {
		return "", fmt.Errorf("a project name can't be longer than %d characters", maxProjectName)
	}
	return name, nil
}

// SwitchProject ends the running session and goes on with another project at the
// same moment. Lunch is as in EndSession; what is left of it comes off later.
func (t *Tracker) SwitchProject(session *storage.WorkSession, project string, now time.Time, lunch int) error {
	project, err := t.ProjectName(project)
	if err != nil {
		return err
	}
	if project == session.Project {
		return nil
	}
	// Less than a minute isn't worth an entry of its own.
	if now.Sub(session.StartTime) < time.Minute {
		return t.db.SetProject(session.ID, project)
	}
	if err := t.EndSession(session, now, lunch); err != nil {
		return err
	}
	return t.db.InsertSession(&storage.WorkSession{Date: now, StartTime: now, Project: project})
}

// RenameProject gives a project another name, or none.
func (t *Tracker) RenameProject(from, to string) error {
	to, err := tidyProject(to)
	if err != nil {
		return err
	}
	// Keep the spelling of another project that this one is put together with.
	if !strings.EqualFold(from, to) {
		if to, err = t.ProjectName(to); err != nil {
			return err
		}
	}
	return t.db.RenameProject(from, to)
}
