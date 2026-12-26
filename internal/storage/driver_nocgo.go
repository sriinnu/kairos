//go:build !cgo

package storage

import (
	"database/sql"
	"database/sql/driver"

	"modernc.org/sqlite"
)

// Without a C compiler, such as when Kairos for Mac is built on another system,
// SQLite comes as plain Go. It gets the name of the C one, so nothing else has to
// know which it is.
func init() { sql.Register("sqlite3", &goDriver{}) }

type goDriver struct{ sqlite.Driver }

// Open waits for another Kairos as long as the C driver does.
func (d *goDriver) Open(path string) (driver.Conn, error) {
	return d.Driver.Open(path + "?_pragma=busy_timeout(5000)")
}
