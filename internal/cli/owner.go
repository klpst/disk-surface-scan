package cli

import (
	"os"
	"strconv"
)

// releaseToInvoker gives paths back to the user who ran sudo. A normal run
// leaves ownership alone. SUDO_UID and SUDO_GID are set by sudo and are empty
// otherwise.
func releaseToInvoker(paths ...string) {
	uid, gid, ok := parseSudoOwner(os.Geteuid(), os.Getenv("SUDO_UID"), os.Getenv("SUDO_GID"))
	if !ok {
		return
	}
	for _, p := range paths {
		if p == "" || p == "." || p == string(os.PathSeparator) {
			continue
		}
		_ = os.Chown(p, uid, gid)
	}
}

func parseSudoOwner(euid int, uidEnv, gidEnv string) (uid, gid int, ok bool) {
	if euid != 0 || uidEnv == "" || gidEnv == "" {
		return 0, 0, false
	}
	uid, err1 := strconv.Atoi(uidEnv)
	gid, err2 := strconv.Atoi(gidEnv)
	if err1 != nil || err2 != nil || uid < 0 || gid < 0 {
		return 0, 0, false
	}
	return uid, gid, true
}
