//go:build !unix

package scripthost

import "time"

func limitProcess(time.Duration) {}
