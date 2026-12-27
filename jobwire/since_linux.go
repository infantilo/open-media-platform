package jobwire

import "golang.org/x/sys/unix"

// sinceMs: Anlagezeit (statx btime) — sie bleibt beim Umbenennen erhalten und wird, anders als die Änderungszeit, beim
// Kopieren nicht übernommen. Dateisysteme ohne btime (manche Netzlaufwerke): ctime.
func sinceMs(path string) int64 {
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BTIME|unix.STATX_CTIME, &st); err != nil {
		return 0
	}
	t := st.Ctime
	if st.Mask&unix.STATX_BTIME != 0 && st.Btime.Sec > 0 {
		t = st.Btime
	}
	return t.Sec*1000 + int64(t.Nsec)/1e6
}
