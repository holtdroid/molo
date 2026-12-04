package apps

import (
	"archive/zip"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestParseAPKRecovers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.apk")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("resources.arsc")
	chunk := make([]byte, 20)
	binary.LittleEndian.PutUint16(chunk[0:], 0x0002)
	binary.LittleEndian.PutUint16(chunk[2:], 12)
	binary.LittleEndian.PutUint32(chunk[4:], 1<<20)
	binary.LittleEndian.PutUint32(chunk[8:], 1)
	binary.LittleEndian.PutUint16(chunk[12:], 0x0200)
	binary.LittleEndian.PutUint16(chunk[14:], 288)
	binary.LittleEndian.PutUint32(chunk[16:], 1<<16)
	_, _ = w.Write(chunk)
	_ = zw.Close()
	_ = f.Close()
	if _, _, err := parseAPK(path); err == nil {
		t.Fatal("a broken build parsed")
	}
}
