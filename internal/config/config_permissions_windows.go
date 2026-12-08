package config

import (
	"errors"

	"golang.org/x/sys/windows"
)

func restrictConfigFile(path string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	descriptor, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	dacl, _, err := descriptor.DACL()
	if err != nil {
		return err
	}
	const security = windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, security, nil, nil, dacl, nil); err != nil {
		return err
	}
	applied, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, security)
	if err != nil {
		return err
	}
	control, _, err := applied.Control()
	if err != nil {
		return err
	}
	entries, _, err := applied.DACL()
	if err != nil {
		return err
	}
	if control&windows.SE_DACL_PROTECTED == 0 || entries == nil || entries.AceCount != 1 {
		return errors.New("private Windows ACL was not applied")
	}
	return nil
}
