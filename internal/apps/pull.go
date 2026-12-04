package apps

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/holtdroid/holtdroid/contract"
)

// PathOf is the device path of the app's base build, from `pm path`.
func PathOf(ctx context.Context, r Runner, pkg string) (string, error) {
	if err := Valid(pkg); err != nil {
		return "", err
	}
	res, err := r.ADBRun(ctx, contract.ADBRunRequest{Cmd: "pm path " + pkg, TimeoutMS: 15000})
	if err != nil {
		return "", err
	}
	var first string
	for line := range strings.Lines(res.Output) {
		p, ok := strings.CutPrefix(strings.TrimSpace(line), "package:")
		if !ok || !strings.HasPrefix(p, "/") {
			continue
		}
		if strings.HasSuffix(p, "/base.apk") {
			return p, nil
		}
		if first == "" {
			first = p
		}
	}
	if first == "" {
		return "", failed("%s is not installed", pkg)
	}
	return first, nil
}

// Pull copies a file of up to limit bytes from the device into w through the
// ADB sync service of the agent's tunnel.
func Pull(ctx context.Context, agentURL string, hc *http.Client, path string, limit int64, w io.Writer) (int64, error) {
	if path == "" || len(path) > 1024 || strings.ContainsRune(path, 0) {
		return 0, fmt.Errorf("%w: device path %q", ErrInvalid, clip(path, 80))
	}
	c, closeConn, err := dialADB(ctx, agentURL, hc)
	if err != nil {
		return 0, err
	}
	defer closeConn()
	if err := c.connect(); err != nil {
		return 0, err
	}
	return c.pull(path, limit, w)
}

func syncRequest(id, arg string) []byte {
	b := make([]byte, 8+len(arg))
	copy(b, id)
	binary.LittleEndian.PutUint32(b[4:], uint32(len(arg)))
	copy(b[8:], arg)
	return b
}

func (c *adbConn) pull(path string, limit int64, w io.Writer) (int64, error) {
	remote, err := c.open("sync:", "copy files")
	if err != nil {
		return 0, err
	}
	if err := c.write(packet{cmd: cmdWRTE, arg0: installStream, arg1: remote, data: syncRequest("RECV", path)}); err != nil {
		return 0, err
	}
	var buf []byte
	var n int64
	for {
		p, err := c.read()
		if err != nil {
			return n, err
		}
		if p.arg1 != installStream {
			continue
		}
		switch p.cmd {
		case cmdCLSE:
			return n, errors.New("the device closed the copy before it finished")
		case cmdWRTE:
			if err := c.write(packet{cmd: cmdOKAY, arg0: installStream, arg1: remote}); err != nil {
				return n, err
			}
			buf = append(buf, p.data...)
		default:
			continue
		}
		for len(buf) >= 8 {
			id, size := string(buf[:4]), int64(binary.LittleEndian.Uint32(buf[4:8]))
			switch id {
			case "DONE":
				_ = c.write(packet{cmd: cmdWRTE, arg0: installStream, arg1: remote, data: syncRequest("QUIT", "")})
				_ = c.write(packet{cmd: cmdCLSE, arg0: installStream, arg1: remote})
				return n, nil
			case "DATA", "FAIL":
				if size > maxPayload {
					return n, fmt.Errorf("adb sync: chunk of %d bytes", size)
				}
				if int64(len(buf)) < 8+size {
					break
				}
				chunk := buf[8 : 8+size]
				if id == "FAIL" {
					return n, failed("copying %s: %s", path, clip(string(bytes.ToValidUTF8(chunk, nil)), 200))
				}
				if n+size > limit {
					return n, fmt.Errorf("%w: %s is larger than %d bytes", ErrTooLarge, path, limit)
				}
				if _, err := w.Write(chunk); err != nil {
					return n, err
				}
				n += size
				buf = buf[8+size:]
				continue
			default:
				return n, fmt.Errorf("adb sync: unexpected %q", id)
			}
			break
		}
	}
}
