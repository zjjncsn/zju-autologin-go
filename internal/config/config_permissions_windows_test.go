package config

import (
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestSetupWindowsFilePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := Setup(path, "79", 0, false, nil, func() (string, string, error) {
		return "test-user", "test-password", nil
	}); err != nil {
		t.Fatal(err)
	}
	desc, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := desc.Control()
	acl, _, err := desc.DACL()
	if control&windows.SE_DACL_PROTECTED == 0 {
		if acl != nil {
			t.Logf("ACL has %d access entries", acl.AceCount)
		}
		t.Fatalf("configuration ACL must block inheritance, control=%x", control)
	}
	if err != nil || acl == nil || acl.AceCount != 1 {
		t.Fatal("configuration should have exactly one explicit access entry")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(desc.String(), ";;;"+user.User.Sid.String()+")") {
		t.Fatal("configuration access entry must belong to the current user")
	}
}
