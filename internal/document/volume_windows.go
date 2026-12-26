package document

import "golang.org/x/sys/windows"

// 仅接受本地盘符，排除 UNC、设备路径和映射的网络驱动器。
func checkVolume(root string) error {
	if len(root) != 3 || root[1] != ':' {
		return ErrForbidden
	}
	path, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return ErrForbidden
	}
	switch windows.GetDriveType(path) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_CDROM, windows.DRIVE_RAMDISK:
		return nil
	case windows.DRIVE_NO_ROOT_DIR:
		return ErrNotFound
	default:
		return ErrForbidden
	}
}
