//go:build !windows

package updater

import "net/url"

func getWindowsSystemProxy() *url.URL {
	return nil
}
