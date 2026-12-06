//go:build windows

package offline

import "golang.org/x/sys/windows"

// freeSpace is what the folder's disk has free for this user (the folder, or the nearest one that exists).
func freeSpace(dir string) (int64, error) {
	p, err := windows.UTF16PtrFromString(existing(dir))
	if err != nil {
		return 0, err
	}
	var free, total, all uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &all); err != nil {
		return 0, err
	}
	return int64(free), nil
}
