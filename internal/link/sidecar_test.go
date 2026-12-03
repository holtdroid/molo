package link

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/provider/fake"
)

func startSidecar(t *testing.T, bin string) (*Client, Status) {
	t.Helper()
	dir := shortDir(t)
	c := &Client{Socket: filepath.Join(dir, "link.sock")}
	var logs bytes.Buffer
	cmd := exec.CommandContext(t.Context(), bin, "--key", filepath.Join(dir, "key"), "--socket", c.Socket, "--bind", "127.0.0.1:0")
	cmd.Stderr = &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			t.Logf("molo-link: %s", logs.String())
		}
	})
	deadline := time.Now().Add(10 * time.Second)
	for {
		st, err := c.Status(t.Context())
		if err == nil {
			return c, st
		}
		if time.Now().After(deadline) {
			t.Fatalf("sidecar not ready: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestTwoSidecarsCarryTheProviderContract(t *testing.T) {
	bin := os.Getenv("MOLO_LINK_BIN")
	if bin == "" {
		t.Skip("MOLO_LINK_BIN not set; run make link-check")
	}
	ctx := t.Context()
	main, mainSt := startSidecar(t, bin)
	sub, subSt := startSidecar(t, bin)
	if err := main.Trust(ctx, []Peer{{ID: subSt.ID, Addrs: subSt.Addrs}}); err != nil {
		t.Fatal(err)
	}
	if err := sub.Trust(ctx, []Peer{{ID: mainSt.ID, Addrs: mainSt.Addrs}}); err != nil {
		t.Fatal(err)
	}

	ln, err := sub.Listen(ctx, ALPNHTTP, filepath.Join(shortDir(t), "http.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	base := "http://node-" + subSt.ID[:16] + ".link"
	p := fake.New(fake.Config{Slots: 1, PublicURL: base})
	mux := http.NewServeMux()
	contract.RegisterProvider(contract.NewAPI(mux, "sub"), p)
	mux.Handle("/echo/", echoHandler())
	serveHTTP(t, ln, mux)

	hc := &http.Client{Transport: main.Transport(subSt.ID), Timeout: 10 * time.Second}
	capacity, err := contract.NewProviderClient(base, hc).Capacity(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(capacity.Slots) != 1 {
		t.Fatalf("capacity %+v", capacity)
	}

	resp, err := hc.Get("http://172.18.0.5:8090/echo/agent")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if want := "GET 172.18.0.5:8090/echo/agent " + mainSt.ID + " 172.18.0.5:8090"; string(body) != want {
		t.Fatalf("body %q, want %q", body, want)
	}

	st, err := main.Status(ctx)
	if err != nil || len(st.Peers) == 0 || st.Peers[0].ID != subSt.ID || st.Peers[0].Path != "direct" {
		t.Fatalf("status %+v, %v", st, err)
	}

	if err := sub.Trust(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := contract.NewProviderClient(base, &http.Client{Transport: main.Transport(subSt.ID), Timeout: 5 * time.Second}).Capacity(ctx); err == nil {
		t.Fatal("revoked main still reaches the sub")
	}
}
