package work

import (
	"errors"
	"unicode/utf8"
)

// CheckProject validates the stored name, including any whitespace in a transfer.
func CheckProject(name string) error {
	if utf8.RuneCountInString(name) > 100 {
		return errors.New("a project name can't be longer than 100 characters")
	}
	return nil
}
