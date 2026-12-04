package apps

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// ADBPath is the agent's ADB tunnel: the adb transport protocol in binary
// WebSocket messages, relayed to adbd behind the agent's service filter.
const ADBPath = "/adb"

const (
	cmdCNXN uint32 = 0x4e584e43
	cmdAUTH uint32 = 0x48545541
	cmdOPEN uint32 = 0x4e45504f
	cmdOKAY uint32 = 0x59414b4f
	cmdCLSE uint32 = 0x45534c43
	cmdWRTE uint32 = 0x45545257

	adbVersion    uint32 = 0x01000001
	maxPayload           = 256 << 10
	maxReply             = 1 << 20
	wsChunk              = 64 << 10
	maxOutput            = 16 << 10
	InstallLimit         = 10 * time.Minute
	installStream uint32 = 1
)

type packet struct {
	cmd, arg0, arg1 uint32
	data            []byte
}

// InstallCmd installs a build of size bytes from stdin, replacing an
// installed one and keeping its data, allowing downgrades and granting its
// runtime permissions.
func InstallCmd(size int64) string {
	return fmt.Sprintf("cmd package install -r -d -g -S %d", size)
}

// Install streams size bytes of apk into `cmd package install` on the
// device behind the agent at agentURL.
func Install(ctx context.Context, agentURL string, hc *http.Client, apk io.Reader, size int64) error {
	ctx, cancel := context.WithTimeout(ctx, InstallLimit)
	defer cancel()
	c, closeConn, err := dialADB(ctx, agentURL, hc)
	if err != nil {
		return err
	}
	defer closeConn()
	out, err := c.install(apk, size)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("installing took longer than %s", InstallLimit)
	}
	if err != nil {
		return err
	}
	return installResult(out)
}

func dialADB(ctx context.Context, agentURL string, hc *http.Client) (*adbConn, func(), error) {
	ws, resp, err := websocket.Dial(ctx, strings.TrimRight(agentURL, "/")+ADBPath, &websocket.DialOptions{HTTPClient: hc})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return nil, nil, fmt.Errorf("reaching the device's ADB tunnel: %w", err)
	}
	ws.SetReadLimit(maxReply + 24)
	return &adbConn{rw: websocket.NetConn(ctx, ws, websocket.MessageBinary)}, func() { _ = ws.CloseNow() }, nil
}

func installResult(out string) error {
	if strings.Contains(out, "Success") {
		return nil
	}
	reason := lastLine(out)
	if reason == "" {
		reason = "the device closed the install without a result"
	}
	return failed("installing: %s", reason)
}

type adbConn struct {
	rw  io.ReadWriter
	max int
	out strings.Builder
}

func (c *adbConn) install(apk io.Reader, size int64) (string, error) {
	if err := c.connect(); err != nil {
		return "", err
	}
	remote, err := c.open("exec:"+InstallCmd(size), "install apps")
	if err != nil {
		return "", err
	}
	buf := make([]byte, c.max)
	sent := int64(0)
	for sent < size {
		n, rerr := io.ReadFull(apk, buf[:min(int64(len(buf)), size-sent)])
		if n > 0 {
			if err := c.write(packet{cmd: cmdWRTE, arg0: installStream, arg1: remote, data: buf[:n]}); err != nil {
				return "", err
			}
			closed, err := c.await(remote, cmdOKAY)
			if err != nil {
				return "", err
			}
			if closed {
				return c.out.String(), nil
			}
			sent += int64(n)
		}
		if rerr != nil {
			if sent < size {
				return "", fmt.Errorf("reading the build: %w", rerr)
			}
			break
		}
	}
	if _, err := c.await(remote, cmdCLSE); err != nil {
		return "", err
	}
	_ = c.write(packet{cmd: cmdCLSE, arg0: installStream, arg1: remote})
	return c.out.String(), nil
}

func (c *adbConn) connect() error {
	if err := c.write(packet{cmd: cmdCNXN, arg0: adbVersion, arg1: maxPayload, data: []byte("host::\x00")}); err != nil {
		return err
	}
	p, err := c.read()
	if err != nil {
		return fmt.Errorf("adb handshake: %w", err)
	}
	switch p.cmd {
	case cmdCNXN:
	case cmdAUTH:
		return errors.New("the device asks for ADB authorization, which Molo doesn't do")
	default:
		return fmt.Errorf("adb handshake: unexpected packet %#x", p.cmd)
	}
	c.max = maxPayload
	if p.arg1 > 0 && int(p.arg1) < c.max {
		c.max = int(p.arg1)
	}
	return nil
}

func (c *adbConn) open(service, what string) (uint32, error) {
	if err := c.write(packet{cmd: cmdOPEN, arg0: installStream, data: append([]byte(service), 0)}); err != nil {
		return 0, err
	}
	for {
		p, err := c.read()
		if err != nil {
			return 0, err
		}
		if p.arg1 != installStream {
			continue
		}
		switch p.cmd {
		case cmdOKAY:
			return p.arg0, nil
		case cmdCLSE:
			return 0, fmt.Errorf("the device's ADB tunnel refused to %s", what)
		}
	}
}

// await reads until the stream gets want, collecting and acknowledging
// what the device prints; closed reports that the device ended the stream.
func (c *adbConn) await(remote, want uint32) (closed bool, err error) {
	for {
		p, err := c.read()
		if err != nil {
			return false, err
		}
		if p.arg1 != installStream {
			continue
		}
		switch p.cmd {
		case cmdWRTE:
			if c.out.Len() < maxOutput {
				c.out.Write(p.data[:min(len(p.data), maxOutput-c.out.Len())])
			}
			if err := c.write(packet{cmd: cmdOKAY, arg0: installStream, arg1: remote}); err != nil {
				return false, err
			}
		case cmdCLSE:
			return true, nil
		case cmdOKAY:
			if want == cmdOKAY {
				return false, nil
			}
		}
	}
}

func (c *adbConn) write(p packet) error {
	b := make([]byte, 24+len(p.data))
	le := binary.LittleEndian
	le.PutUint32(b[0:], p.cmd)
	le.PutUint32(b[4:], p.arg0)
	le.PutUint32(b[8:], p.arg1)
	le.PutUint32(b[12:], uint32(len(p.data)))
	var sum uint32
	for _, x := range p.data {
		sum += uint32(x)
	}
	le.PutUint32(b[16:], sum)
	le.PutUint32(b[20:], p.cmd^0xffffffff)
	copy(b[24:], p.data)
	for len(b) > 0 {
		n := min(wsChunk, len(b))
		if _, err := c.rw.Write(b[:n]); err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

func (c *adbConn) read() (packet, error) {
	var h [24]byte
	if _, err := io.ReadFull(c.rw, h[:]); err != nil {
		return packet{}, err
	}
	le := binary.LittleEndian
	p := packet{cmd: le.Uint32(h[0:]), arg0: le.Uint32(h[4:]), arg1: le.Uint32(h[8:])}
	if le.Uint32(h[20:]) != p.cmd^0xffffffff {
		return packet{}, errors.New("adb: bad packet magic")
	}
	n := le.Uint32(h[12:])
	if n > maxReply {
		return packet{}, fmt.Errorf("adb: payload of %d bytes", n)
	}
	if n > 0 {
		p.data = make([]byte, n)
		if _, err := io.ReadFull(c.rw, p.data); err != nil {
			return packet{}, err
		}
	}
	return p, nil
}
