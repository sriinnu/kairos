package privatefile

import (
	"os"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsPathPermissions(t *testing.T) {
	user, err := windows.StringToSid("S-1-5-21-1-2-3-1001")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		acl string
		ok  bool
	}{
		{"(A;;FA;;;SY)(A;;FA;;;BA)(A;;FR;;;BU)", true},
		{"(A;;FA;;;S-1-15-3-1-2-3)(A;;FA;;;S-1-15-2-1)", true},
		{"(A;;FA;;;S-1-15-3-1-2-3)(A;;FW;;;BU)", false},
		{"(A;;FW;;;BU)", false},
		{"(A;;FA;;;WD)", false},
		{"(A;;SD;;;AU)", false},
		{"(A;;DC;;;BU)", false},
	} {
		sd, err := windows.SecurityDescriptorFromString("O:" + user.String() + "D:" + tc.acl)
		if err != nil {
			t.Fatal(err)
		}
		if err := checkWindowsAccess("test", sd, user, readable); (err == nil) != tc.ok {
			t.Errorf("ACL %q, got %v", tc.acl, err)
		}
	}
	if err := CheckAccess("test", reparseInfo{}, false); err == nil || !strings.Contains(err.Error(), "reparse point") {
		t.Error("did not reject reparse point before checking permissions")
	}
}

type reparseInfo struct{ os.FileInfo }

func (reparseInfo) Sys() any {
	return &syscall.Win32FileAttributeData{FileAttributes: windows.FILE_ATTRIBUTE_REPARSE_POINT}
}
