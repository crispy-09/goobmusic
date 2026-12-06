//go:build !windows

package offline

import "golang.org/x/sys/unix"

// freeSpace is what the folder's disk has free for this user (the folder, or the nearest one that exists).
func freeSpace(dir string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(existing(dir), &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}
