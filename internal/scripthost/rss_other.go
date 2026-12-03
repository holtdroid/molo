//go:build !linux

package scripthost

func rss(int) (int64, bool) { return 0, false }
