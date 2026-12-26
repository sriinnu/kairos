package privatefile

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsPrivateACL(t *testing.T) {
	user, err := windows.StringToSid("S-1-5-21-1-2-3-1001")
	if err != nil {
		t.Fatal(err)
	}
	owner := "O:" + user.String()
	for _, tc := range []struct {
		sddl string
		ok   bool
	}{
		{owner + "D:P(A;;FA;;;" + user.String() + ")(A;;FA;;;SY)(A;;FA;;;BA)", true},
		{owner + "D:(A;ID;FR;;;BU)", false},
		{owner + "D:(A;OICIIO;FR;;;AU)", false},
		{owner + "D:(A;;FA;;;WD)", false},
		{"O:BUD:(A;;FA;;;SY)", false},
		{owner, false},
	} {
		sd, err := windows.SecurityDescriptorFromString(tc.sddl)
		if err != nil {
			t.Fatal(err)
		}
		if err := checkWindowsAccess("test", sd, user, private); (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.sddl, err)
		}
	}
}

func TestWindowsPrivateFilesInReadableFolder(t *testing.T) {
	dir := t.TempDir()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FR;;;BU)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	if err := CheckDataDirectory(dir); err == nil {
		t.Fatal("accepted readable folder for database and sidecars")
	}
	legacy := filepath.Join(dir, "legacy")
	if err := os.WriteFile(legacy, []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Tighten(legacy); err == nil {
		t.Fatal("accepted inherited read access")
	}
	if err := Write(legacy, "replacement"); err == nil {
		t.Fatal("replaced a shared file")
	}
	if data, err := os.ReadFile(legacy); err != nil || string(data) != "sample" {
		t.Fatal("changed the original")
	}
	data := filepath.Join(dir, ".kairos")
	if err := Dir(data); err != nil {
		t.Fatal(err)
	}
	if err := CheckDataDirectory(data); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(dir, "report.txt")
	if err := Write(report, "sample"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{data, report} {
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		if control, _, err := sd.Control(); err != nil || control&windows.SE_DACL_PROTECTED == 0 {
			t.Fatalf("unprotected ACL at %s: %v", path, err)
		}
		if err := checkWindowsAccess(path, sd, user.User.Sid, private); err != nil {
			t.Fatal(err)
		}
	}
	if err := CheckDataDirectory(dir); err == nil {
		t.Fatal("changed permissions on the parent")
	}
}
