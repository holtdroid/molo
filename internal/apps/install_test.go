package apps

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

type adbd struct {
	maxData  uint32
	auth     bool
	refuse   bool
	failAt   int
	result   string
	service  string
	received bytes.Buffer
}

func (d *adbd) serve(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != ADBPath {
			http.NotFound(w, r)
			return
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = ws.CloseNow() }()
		ws.SetReadLimit(1 << 20)
		c := &adbConn{rw: websocket.NetConn(r.Context(), ws, websocket.MessageBinary)}
		if p, err := c.read(); err != nil || p.cmd != cmdCNXN {
			t.Errorf("first packet %+v, %v", p, err)
			return
		}
		if d.auth {
			_ = c.write(packet{cmd: cmdAUTH, arg0: 1, data: make([]byte, 20)})
			return
		}
		_ = c.write(packet{cmd: cmdCNXN, arg0: adbVersion, arg1: d.maxData, data: []byte("device::features=shell_v2")})
		p, err := c.read()
		if err != nil || p.cmd != cmdOPEN {
			t.Errorf("open %+v, %v", p, err)
			return
		}
		d.service = strings.TrimRight(string(p.data), "\x00")
		local, remote := uint32(7), p.arg0
		if d.refuse {
			_ = c.write(packet{cmd: cmdCLSE, arg1: remote})
			return
		}
		_ = c.write(packet{cmd: cmdOKAY, arg0: local, arg1: remote})
		var size int
		_, _ = fmt.Sscanf(d.service, "exec:cmd package install -r -d -g -S %d", &size)
		writes := 0
		for d.received.Len() < size {
			p, err := c.read()
			if err != nil {
				return
			}
			if p.cmd != cmdWRTE {
				continue
			}
			if int(d.maxData) > 0 && len(p.data) > int(d.maxData) {
				t.Errorf("WRTE of %d bytes over the negotiated %d", len(p.data), d.maxData)
			}
			d.received.Write(p.data)
			writes++
			if d.failAt > 0 && writes == d.failAt {
				_ = c.write(packet{cmd: cmdWRTE, arg0: local, arg1: remote, data: []byte(d.result)})
				_ = c.write(packet{cmd: cmdCLSE, arg0: local, arg1: remote})
				return
			}
			_ = c.write(packet{cmd: cmdOKAY, arg0: local, arg1: remote})
		}
		_ = c.write(packet{cmd: cmdWRTE, arg0: local, arg1: remote, data: []byte(d.result)})
		if p, err := c.read(); err != nil || p.cmd != cmdOKAY {
			t.Errorf("no OKAY for the result: %+v, %v", p, err)
		}
		_ = c.write(packet{cmd: cmdCLSE, arg0: local, arg1: remote})
		_, _ = c.read()
	}))
}

func TestInstall(t *testing.T) {
	build := bytes.Repeat([]byte("0123456789abcdef"), 600)
	tests := []struct {
		name    string
		d       adbd
		wantErr string
	}{
		{"success in pieces", adbd{maxData: 1000, result: "Success\n"}, ""},
		{"success in one piece", adbd{maxData: 1 << 20, result: "Success\n"}, ""},
		{"rejected build", adbd{maxData: 4096, result: "Failure [INSTALL_FAILED_NO_MATCHING_ABIS: no native code]\n"}, "INSTALL_FAILED_NO_MATCHING_ABIS"},
		{"closed early", adbd{maxData: 1000, failAt: 2, result: "Failure [INSTALL_PARSE_FAILED_NOT_APK]\n"}, "INSTALL_PARSE_FAILED_NOT_APK"},
		{"refused", adbd{refuse: true}, "refused"},
		{"auth", adbd{auth: true}, "authorization"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := tt.d
			srv := d.serve(t)
			defer srv.Close()
			err := Install(context.Background(), srv.URL+"/", nil, bytes.NewReader(build), int64(len(build)))
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if tt.wantErr == "" && !bytes.Equal(d.received.Bytes(), build) {
				t.Fatalf("the device got %d bytes, want %d", d.received.Len(), len(build))
			}
			if !d.auth && d.service != "exec:"+InstallCmd(int64(len(build))) {
				t.Fatalf("service %q", d.service)
			}
		})
	}
}
