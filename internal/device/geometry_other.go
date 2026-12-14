//go:build (!darwin && !linux) || (linux && !amd64 && !arm64)

package device

func ioctlGeometry(int) (Geometry, error) {
	return Geometry{}, errNoGeometry
}
