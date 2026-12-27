package privatefile

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMacACLInheritedFileWrite(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("/bin/chmod", "+a", "group:everyone allow write,file_inherit,only_inherit", dir).CombinedOutput(); err != nil {
		t.Fatalf("add inheritable ACL: %v: %s", err, out)
	}
	path := filepath.Join(dir, "sample")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("expected a mode-0600 file")
	}
	if err := CheckAccess(path, info, false); err == nil || !strings.Contains(err.Error(), "ACL") {
		t.Fatalf("expected rejection of inherited ACL, got %v", err)
	}
}

func TestMacACLInvalidMetadata(t *testing.T) {
	if err := checkACL(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("accepted unreadable security attributes")
	}
	for name, s := range map[string]macSecurity{
		"truncated":     {size: 8},
		"offset":        {size: 12, offset: 4},
		"length":        {size: 56, offset: 8, length: 68},
		"magic":         {size: 56, offset: 8, length: 44},
		"entry count":   {size: 56, offset: 8, length: 44, magic: 0x012cc16d, count: 129},
		"short entry":   {size: 56, offset: 8, length: 44, magic: 0x012cc16d, count: 1},
		"unknown entry": {size: 80, offset: 8, length: 68, magic: 0x012cc16d, count: 1},
	} {
		if s.check() == nil {
			t.Errorf("accepted invalid %s", name)
		}
	}
}
