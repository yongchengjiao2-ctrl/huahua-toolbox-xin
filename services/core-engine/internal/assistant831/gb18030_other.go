//go:build !windows

package assistant831

func decodeGB18030Bytes(_ []byte) (string, bool) {
	return "", false
}
