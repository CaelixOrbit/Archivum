//go:build !windows

package document

func checkVolume(root string) error {
	if root != "/" {
		return ErrForbidden
	}
	return nil
}
