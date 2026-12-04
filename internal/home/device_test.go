package home

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"testing"

	"github.com/holtdroid/holtdroid/contract"
)

type answer string

func (a answer) ADBRun(_ context.Context, in contract.ADBRunRequest) (contract.ADBRunResult, error) {
	return contract.ADBRunResult{Output: "Broadcasting: Intent { cmp=molo.home/.Apps }\n" + string(a)}, nil
}

func TestDeviceApps(t *testing.T) {
	ctx := context.Background()
	list, err := DeviceApps(ctx, answer("Broadcast completed: result=0, data=\"com.android.camera2\tCamera\nmolo.home\tMolo Home\nbad pkg\tX\ndev.example.notes\tNotes, \"big\"\n\"\n"))
	if err != nil || len(list) != 2 || list[0] != (App{"com.android.camera2", "Camera"}) || list[1].Label != "Notes, \"big\"" {
		t.Fatalf("DeviceApps = %+v, %v", list, err)
	}
	if _, err := DeviceApps(ctx, answer("Broadcast completed: result=0\n")); !errors.Is(err, ErrSilent) {
		t.Fatalf("no receiver = %v", err)
	}
}

func TestDeviceIcon(t *testing.T) {
	ctx := context.Background()
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 48, 48)))
	out, label, err := DeviceIcon(ctx, answer("Broadcast completed: result=0, data=\"Clock\t"+base64.StdEncoding.EncodeToString(buf.Bytes())+"\"\n"), "com.android.deskclock")
	if err != nil || label != "Clock" || !bytes.HasPrefix(out, []byte("\x89PNG")) {
		t.Fatalf("DeviceIcon = %d bytes, %q, %v", len(out), label, err)
	}
	if _, _, err := DeviceIcon(ctx, answer("Broadcast completed: result=0, data=\"\"\n"), "com.android.deskclock"); err == nil {
		t.Fatal("an unknown package gave an icon")
	}
	if _, _, err := DeviceIcon(ctx, answer(""), "a;reboot"); err == nil {
		t.Fatal("a bad package name reached the device")
	}
}
